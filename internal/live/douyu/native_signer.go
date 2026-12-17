package douyu

import (
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	jsIdentifier = `[A-Za-z_][A-Za-z0-9_]*`
	jsNumber     = `(?:0[xX][0-9a-fA-F]+|[0-9]+)`
)

type signerOpKind uint8

const (
	signerAdd signerOpKind = iota + 1
	signerSub
	signerXor
	signerRotate
)

type signerOp struct {
	index int
	kind  signerOpKind
	value uint32
	right bool
}

// nativeSigner is the decoded, immutable signer from one room's homeH5Enc
// response. The remote script only contributes data and a bounded list of
// word operations; no script is compiled or executed at runtime.
type nativeSigner struct {
	version string
	key     [4]uint32
	ops     []signerOp
}

func (s *nativeSigner) sign(realRID, did string, ts int64) string {
	if did == "" {
		did = DefaultDID
	}
	first := md5.Sum([]byte(realRID + did + strconv.FormatInt(ts, 10) + s.version))
	var words [4]uint32
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(first[i*4 : i*4+4])
	}
	xxteaEncrypt(&words, s.key)
	applySignerOps(words[:], s.ops)

	raw := make([]byte, len(words)*4)
	for i, word := range words {
		binary.LittleEndian.PutUint32(raw[i*4:], word)
	}
	return "v=" + s.version + "&did=" + did + "&tt=" + strconv.FormatInt(ts, 10) + "&sign=" + hex.EncodeToString(raw)
}

func xxteaEncrypt(words *[4]uint32, key [4]uint32) {
	for block := 0; block < 4; block += 2 {
		v0, v1 := words[block], words[block+1]
		var sum uint32
		for range 32 {
			sum += 0x9e3779b9
			v0 += ((v1 << 4) + key[0]) ^ (v1 + sum) ^ ((v1 >> 5) + key[1])
			v1 += ((v0 << 4) + key[2]) ^ (v0 + sum) ^ ((v0 >> 5) + key[3])
		}
		words[block], words[block+1] = v0, v1
	}
}

func xxteaDecrypt(words []uint32, key, pair []uint32, rounds []uint32, delta uint32) error {
	if len(words)%2 != 0 || len(rounds) != len(words)/2 || len(key) < 4 || len(pair) < 2 {
		return errors.New("invalid cipher arrays")
	}
	for block := 0; block < len(words); block += 2 {
		v0 := words[block] ^ pair[0]
		v1 := words[block+1] ^ pair[1]
		sum := delta * rounds[block/2]
		for range rounds[block/2] {
			v1 -= (((v0 << 4) ^ (v0 >> 5)) + v0) ^ (sum + key[(sum>>11)&3])
			sum -= delta
			v0 -= (((v1 << 4) ^ (v1 >> 5)) + v1) ^ (sum + key[sum&3])
		}
		words[block], words[block+1] = v0^pair[1], v1^pair[0]
	}
	return nil
}

func applySignerOps(words []uint32, ops []signerOp) {
	for _, op := range ops {
		value := words[op.index]
		switch op.kind {
		case signerAdd:
			words[op.index] = value + op.value
		case signerSub:
			words[op.index] = value - op.value
		case signerXor:
			words[op.index] = value ^ op.value
		case signerRotate:
			shift := op.value & 31
			if shift != 0 {
				if op.right {
					words[op.index] = value>>shift | value<<(32-shift)
				} else {
					words[op.index] = value<<shift | value>>(32-shift)
				}
			}
		}
	}
}

func parseNativeSigner(realRID, script string) (*nativeSigner, error) {
	inner, err := decodeHomeH5Script(script)
	if err != nil {
		return nil, fmt.Errorf("douyu: decode homeH5Enc for room %s: %w", realRID, err)
	}
	signer, err := parseHomeH5Signer(inner)
	if err != nil {
		return nil, fmt.Errorf("douyu: parse homeH5Enc for room %s: %w", realRID, err)
	}
	return signer, nil
}

func decodeHomeH5Script(script string) (string, error) {
	body, errorsList := findNamedFunctionBody(script, "ub98484234")
	if len(errorsList) != 0 {
		return "", errorsList[0]
	}

	sliceDecl := regexp.MustCompile(`\bvar\s+(` + jsIdentifier + `)\s*=\s*(` + jsIdentifier + `)\.slice\(\s*0\s*\)`)
	sliceMatch := sliceDecl.FindStringSubmatch(body)
	if len(sliceMatch) == 0 {
		return "", errors.New("encoded word source declaration missing")
	}
	wordName, sourceName := sliceMatch[1], sliceMatch[2]
	arrays, arrayErrs := collectUint32Arrays(body)
	if len(arrayErrs) != 0 {
		return "", arrayErrs[0]
	}
	encoded, ok := arrays[sourceName]
	if !ok {
		var err error
		encoded, err = findUint32Array(script, sourceName)
		if err == nil {
			arrays[sourceName] = encoded
			ok = true
		}
	}
	if !ok || len(encoded) < 2 || len(encoded)%2 != 0 {
		return "", fmt.Errorf("encoded array %q missing or invalid", sourceName)
	}

	initialRe := regexp.MustCompile(
		`for\s*\(\s*var\s+(` + jsIdentifier + `)\s*=\s*0\s*;\s*(` + jsIdentifier +
			`)\s*<\s*(` + jsNumber + `)\s*;\s*(` + jsIdentifier + `)\+\+\s*\)\s*\{\s*` +
			regexp.QuoteMeta(wordName) + `\[\s*(` + jsIdentifier + `)\s*\]\s*\^=\s*(` + jsNumber + `)\s*;?\s*\}`,
	)
	initial := initialRe.FindStringSubmatchIndex(body)
	if initial == nil {
		return "", errors.New("initial word transform missing")
	}
	initialMatch := initialRe.FindStringSubmatch(body[initial[0]:initial[1]])
	if initialMatch[1] != initialMatch[2] || initialMatch[1] != initialMatch[4] || initialMatch[5] != initialMatch[1] {
		return "", errors.New("initial word transform has inconsistent identifiers")
	}
	wordCount, err := parseUint32Literal(initialMatch[3])
	if err != nil || int(wordCount) != len(encoded) || initialMatch[5] != initialMatch[1] {
		return "", errors.New("initial word transform has invalid range")
	}
	initialXor, err := parseUint32Literal(initialMatch[6])
	if err != nil {
		return "", fmt.Errorf("initial xor: %w", err)
	}
	for i := range encoded {
		encoded[i] ^= initialXor
	}

	deltaLiteral := regexp.MustCompile(`(?i)0x9e3779b9|2654435769`)
	deltaAt := -1
	for _, loc := range deltaLiteral.FindAllStringIndex(body, -1) {
		if loc[0] > initial[1] {
			deltaAt = loc[0]
			break
		}
	}
	if deltaAt < 0 {
		return "", errors.New("cipher delta missing")
	}
	cipherFor := lastRegexpIndex(regexp.MustCompile(`for\s*\(`), body[:deltaAt])
	if cipherFor < initial[1] {
		return "", errors.New("cipher loop missing")
	}
	cipherOpen := strings.Index(body[cipherFor:], "{") + cipherFor
	cipherEnd, err := matchingBrace(body, cipherOpen)
	if err != nil {
		return "", fmt.Errorf("cipher loop: %w", err)
	}
	cipherBlock := body[cipherFor : cipherEnd+1]

	ops, err := parseSignerOps(body[initial[1]:cipherFor], wordName, arrays, len(encoded)-1)
	if err != nil {
		return "", fmt.Errorf("outer word operations: %w", err)
	}
	applySignerOps(encoded, ops)

	cipher, err := parseOuterCipher(cipherBlock, wordName, len(encoded), arrays)
	if err != nil {
		return "", err
	}
	if err := xxteaDecrypt(encoded, cipher.key, cipher.pair, cipher.rounds, cipher.delta); err != nil {
		return "", fmt.Errorf("cipher: %w", err)
	}

	fromCharCode := strings.Index(body[cipherEnd+1:], "String.fromCharCode")
	if fromCharCode < 0 {
		return "", errors.New("string reconstruction missing")
	}
	post := body[cipherEnd+1 : cipherEnd+1+fromCharCode]
	chainRe := regexp.MustCompile(
		`for\s*\(\s*var\s+(` + jsIdentifier + `)\s*=\s*(` + jsNumber + `)\s*;\s*(` + jsIdentifier +
			`)\s*>\s*0\s*;\s*(` + jsIdentifier + `)--\s*\)\s*\{\s*` + regexp.QuoteMeta(wordName) +
			`\[\s*(` + jsIdentifier + `)\s*\]\s*\^=\s*` + regexp.QuoteMeta(wordName) +
			`\[\s*(` + jsIdentifier + `)\s*-\s*1\s*\]\s*;?\s*\}`,
	)
	chain := chainRe.FindStringSubmatch(post)
	if len(chain) == 0 || chain[1] != chain[3] || chain[1] != chain[4] || chain[1] != chain[5] || chain[6] != chain[1] {
		return "", errors.New("reverse xor chain missing or invalid")
	}
	chainStart, err := parseUint32Literal(chain[2])
	if err != nil || int(chainStart) != len(encoded)-1 {
		return "", errors.New("reverse xor chain has invalid start")
	}
	for i := len(encoded) - 1; i > 0; i-- {
		encoded[i] ^= encoded[i-1]
	}
	finalRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(wordName) + `\[\s*0\s*\]\s*\^=\s*(` + jsNumber + `)\s*;`)
	finalMatch := finalRe.FindStringSubmatch(post)
	if len(finalMatch) == 0 {
		return "", errors.New("final word xor missing")
	}
	finalXor, err := parseUint32Literal(finalMatch[1])
	if err != nil {
		return "", fmt.Errorf("final word xor: %w", err)
	}
	encoded[0] ^= finalXor

	raw := make([]byte, len(encoded)*4)
	for i, word := range encoded {
		binary.LittleEndian.PutUint32(raw[i*4:], word)
	}
	if !utf8.Valid(raw) {
		limit := min(len(raw), 32)
		return "", fmt.Errorf("decoded signer is not UTF-8: %x", raw[:limit])
	}
	inner := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(inner, "(function") || !strings.Contains(inner, "CryptoJS.MD5") {
		return "", errors.New("decoded signer has unexpected shape")
	}
	return inner, nil
}

type outerCipher struct {
	key    []uint32
	pair   []uint32
	rounds []uint32
	delta  uint32
}

func parseOuterCipher(block, wordName string, wordCount int, arrays map[string][]uint32) (outerCipher, error) {
	var out outerCipher
	compact := compactJS(block)
	if !strings.Contains(compact, ">>>5") || !strings.Contains(compact, ">>>11") {
		return out, errors.New("cipher uses an unsupported round function")
	}

	deltaRe := regexp.MustCompile(`(?i)(0x9e3779b9|2654435769)`)
	deltaMatches := deltaRe.FindAllString(block, -1)
	if len(deltaMatches) == 0 {
		return out, errors.New("cipher delta missing")
	}
	delta, err := parseUint32Literal(deltaMatches[0])
	if err != nil {
		return out, fmt.Errorf("cipher delta: %w", err)
	}
	out.delta = delta

	keyRe := regexp.MustCompile(`sum\s*\+\s*(` + jsIdentifier + `)\s*\[`)
	keyMatch := keyRe.FindStringSubmatch(block)
	if len(keyMatch) == 0 {
		return out, errors.New("cipher key reference missing")
	}
	out.key = arrays[keyMatch[1]]

	roundsRe := regexp.MustCompile(`sum\s*=\s*` + jsIdentifier + `\s*\*\s*(` + jsIdentifier + `)\s*\[`)
	roundsMatch := roundsRe.FindStringSubmatch(block)
	if len(roundsMatch) == 0 {
		return out, errors.New("cipher round table missing")
	}
	out.rounds = arrays[roundsMatch[1]]

	pairRe := regexp.MustCompile(
		`=` + regexp.QuoteMeta(wordName) + `\[\s*` + jsIdentifier + `\s*\]\s*\^\s*(` + jsIdentifier +
			`)\s*\[\s*0\s*\]\s*,\s*` + jsIdentifier + `\s*=\s*` + regexp.QuoteMeta(wordName) +
			`\[\s*` + jsIdentifier + `\s*\+\s*1\s*\]\s*\^\s*(` + jsIdentifier + `)\s*\[\s*1\s*\]`,
	)
	pairMatch := pairRe.FindStringSubmatch(block)
	if len(pairMatch) == 0 || pairMatch[1] != pairMatch[2] {
		return out, errors.New("cipher pair key missing")
	}
	out.pair = arrays[pairMatch[1]]

	if len(out.key) < 4 || len(out.pair) < 2 || len(out.rounds) != wordCount/2 {
		return out, errors.New("cipher has invalid key or round arrays")
	}
	return out, nil
}

func parseHomeH5Signer(source string) (*nativeSigner, error) {
	header := regexp.MustCompile(`\(\s*function\s*(?:` + jsIdentifier + `)?\s*\(([^)]*)\)\s*\{`)
	headerLoc := header.FindStringIndex(source)
	if headerLoc == nil {
		return nil, errors.New("anonymous signer function missing")
	}
	headerMatch := header.FindStringSubmatch(source[headerLoc[0]:headerLoc[1]])
	if len(headerMatch) == 0 {
		return nil, errors.New("signer parameters missing")
	}
	paramNames := regexp.MustCompile(`\s*,\s*`).Split(strings.TrimSpace(headerMatch[1]), -1)
	if len(paramNames) != 3 {
		return nil, errors.New("signer must take room, device and time")
	}
	open := headerLoc[1] - 1
	end, err := matchingBrace(source, open)
	if err != nil {
		return nil, fmt.Errorf("signer body: %w", err)
	}
	body := source[open : end+1]

	md5Re := regexp.MustCompile(
		`\bvar\s+(` + jsIdentifier + `)\s*=\s*(` + jsIdentifier + `)\s*\+\s*(` + jsIdentifier +
			`)\s*\+\s*(` + jsIdentifier + `)\s*\+\s*"([^"]+)"\s*;\s*var\s*(` + jsIdentifier +
			`)\s*=\s*CryptoJS\.MD5\(\s*(` + jsIdentifier + `)\s*\)\.toString\(\)`,
	)
	md5Match := md5Re.FindStringSubmatch(body)
	if len(md5Match) == 0 {
		return nil, errors.New("MD5 input construction missing")
	}
	if md5Match[2] != paramNames[0] || md5Match[3] != paramNames[1] || md5Match[4] != paramNames[2] ||
		md5Match[1] != md5Match[7] {
		return nil, errors.New("MD5 input uses unexpected arguments")
	}
	version := md5Match[5]

	compact := compactJS(body)
	for _, marker := range []string{".length/8", "parseInt(", "0xff00", ">>>8", "<<24", "&did=", "&tt=", "&sign="} {
		if !strings.Contains(compact, marker) {
			return nil, fmt.Errorf("unsupported signer shape: missing %s", marker)
		}
	}

	arrays, arrayErrs := collectUint32Arrays(body)
	if len(arrayErrs) != 0 {
		return nil, arrayErrs[0]
	}
	var keyName string
	var key []uint32
	for name, values := range arrays {
		if len(values) != 4 {
			continue
		}
		if keyName != "" {
			return nil, errors.New("multiple signer key arrays")
		}
		keyName, key = name, values
	}
	if keyName == "" {
		return nil, errors.New("signer key array missing")
	}

	var wordName string
	emptyArray := regexp.MustCompile(`\bvar\s+(` + jsIdentifier + `)\s*=\s*\[\s*\]\s*;`)
	emptyMatch := emptyArray.FindStringSubmatch(body)
	if len(emptyMatch) == 0 {
		return nil, errors.New("signer word array missing")
	}
	wordName = emptyMatch[1]

	deltaRe := regexp.MustCompile(`(?i)(0x9e3779b9|2654435769)`)
	deltaLoc := deltaRe.FindStringIndex(body)
	if deltaLoc == nil {
		return nil, errors.New("signer cipher delta missing")
	}
	cipherFor := lastRegexpIndex(regexp.MustCompile(`for\s*\(`), body[:deltaLoc[0]])
	if cipherFor < 0 {
		return nil, errors.New("signer cipher loop missing")
	}
	cipherOpen := strings.Index(body[cipherFor:], "{") + cipherFor
	cipherEnd, err := matchingBrace(body, cipherOpen)
	if err != nil {
		return nil, fmt.Errorf("signer cipher loop: %w", err)
	}
	if !strings.Contains(compactJS(body[cipherFor:cipherEnd+1]), ">>>5") {
		return nil, errors.New("signer cipher uses an unsupported round function")
	}

	hexBlock := regexp.MustCompile(`\bvar\s+(` + jsIdentifier + `)\s*=\s*['"]0123456789abcdef['"]\.split\(['"]['"]\)`)
	hexLoc := hexBlock.FindStringIndex(body[cipherEnd+1:])
	if hexLoc == nil {
		return nil, errors.New("signer hex conversion missing")
	}
	opsEnd := cipherEnd + 1 + hexLoc[0]
	for opsEnd > cipherEnd+1 && (body[opsEnd-1] == ' ' || body[opsEnd-1] == '\t' || body[opsEnd-1] == '\r' || body[opsEnd-1] == '\n' || body[opsEnd-1] == '{') {
		opsEnd--
	}
	ops, err := parseSignerOps(body[cipherEnd+1:opsEnd], wordName, arrays, 3)
	if err != nil {
		return nil, fmt.Errorf("signer word operations: %w", err)
	}

	var keyArray [4]uint32
	copy(keyArray[:], key)
	return &nativeSigner{version: version, key: keyArray, ops: ops}, nil
}

func parseSignerOps(segment, wordName string, arrays map[string][]uint32, maxWord int) ([]signerOp, error) {
	word := regexp.QuoteMeta(wordName)
	binaryOp := regexp.MustCompile(
		`^` + word + `\s*\[\s*([0-9]+)\s*\]\s*(\+=|-=|\^=)\s*(` + jsIdentifier + `)\s*\[\s*([0-9]+)\s*\]\s*;?\s*`,
	)
	rotate := regexp.MustCompile(
		`^` + word + `\s*\[\s*([0-9]+)\s*\]\s*=\s*\(` + word + `\s*\[\s*([0-9]+)\s*\]\s*(<<|>>>)\s*\((` +
			jsIdentifier + `)\s*\[\s*([0-9]+)\s*\]\s*%\s*16\)\)\s*\|\s*\(` + word + `\s*\[\s*([0-9]+)\s*\]\s*(<<|>>>)\s*\(32\s*-\s*\((` +
			jsIdentifier + `)\s*\[\s*([0-9]+)\s*\]\s*%\s*16\)\)\)\s*;?\s*`,
	)

	trim := func(value string) string {
		return strings.TrimLeft(value, " \t\r\n;")
	}
	segment = trim(segment)
	var ops []signerOp
	for segment != "" {
		if match := binaryOp.FindStringSubmatch(segment); match != nil {
			consumed := binaryOp.FindStringIndex(segment)[1]
			index, err := parseSignerIndex(match[1], maxWord)
			if err != nil {
				return nil, err
			}
			keyIndex, err := parseSignerIndex(match[4], len(arrays[match[3]])-1)
			if err != nil {
				return nil, fmt.Errorf("operation key: %w", err)
			}
			value := arrays[match[3]][keyIndex]
			kind := signerAdd
			switch match[2] {
			case "-=":
				kind = signerSub
			case "^=":
				kind = signerXor
			}
			ops = append(ops, signerOp{index: index, kind: kind, value: value})
			segment = trim(segment[consumed:])
			continue
		}
		if match := rotate.FindStringSubmatch(segment); match != nil {
			consumed := rotate.FindStringIndex(segment)[1]
			index, err := parseSignerIndex(match[1], maxWord)
			if err != nil {
				return nil, err
			}
			operand1, err := parseSignerIndex(match[2], maxWord)
			if err != nil || operand1 != index {
				return nil, errors.New("rotation has inconsistent first operand")
			}
			operand2, err := parseSignerIndex(match[6], maxWord)
			if err != nil || operand2 != index {
				return nil, errors.New("rotation has inconsistent second operand")
			}
			key1, err := parseSignerIndex(match[5], len(arrays[match[4]])-1)
			if err != nil {
				return nil, fmt.Errorf("rotation key: %w", err)
			}
			key2, err := parseSignerIndex(match[9], len(arrays[match[8]])-1)
			if err != nil {
				return nil, fmt.Errorf("rotation key: %w", err)
			}
			if match[4] != match[8] || key1 != key2 || match[3] == match[7] {
				return nil, errors.New("rotation has inconsistent shifts")
			}
			ops = append(ops, signerOp{
				index: index,
				kind:  signerRotate,
				value: arrays[match[4]][key1] % 16,
				right: match[3] == ">>>",
			})
			segment = trim(segment[consumed:])
			continue
		}
		return nil, fmt.Errorf("unsupported word operation near %.40q", segment)
	}
	return ops, nil
}

func parseSignerIndex(raw string, max int) (int, error) {
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 || value > max {
		return 0, fmt.Errorf("index %q out of range", raw)
	}
	return value, nil
}

func collectUint32Arrays(source string) (map[string][]uint32, []error) {
	decl := regexp.MustCompile(`\bvar\s+(` + jsIdentifier + `)\s*=\s*\[([^\]]*)\]`)
	arrays := make(map[string][]uint32)
	var errs []error
	for _, match := range decl.FindAllStringSubmatch(source, -1) {
		values, err := parseUint32Array(match[2])
		if err != nil {
			errs = append(errs, fmt.Errorf("array %s: %w", match[1], err))
			continue
		}
		if previous, ok := arrays[match[1]]; ok && !equalUint32s(previous, values) {
			errs = append(errs, fmt.Errorf("array %s declared with conflicting values", match[1]))
			continue
		}
		arrays[match[1]] = values
	}
	return arrays, errs
}

func findUint32Array(source, name string) ([]uint32, error) {
	decl := regexp.MustCompile(`\bvar\s+` + regexp.QuoteMeta(name) + `\s*=\s*\[([^\]]*)\]`)
	match := decl.FindStringSubmatch(source)
	if len(match) == 0 {
		return nil, fmt.Errorf("array %s missing", name)
	}
	values, err := parseUint32Array(match[1])
	if err != nil {
		return nil, fmt.Errorf("array %s: %w", name, err)
	}
	return values, nil
}

func parseUint32Array(raw string) ([]uint32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	values := make([]uint32, len(parts))
	for i, part := range parts {
		value, err := parseUint32Literal(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	return values, nil
}

func parseUint32Literal(raw string) (uint32, error) {
	raw = strings.TrimSpace(raw)
	var (
		value uint64
		err   error
	)
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		value, err = strconv.ParseUint(raw[2:], 16, 32)
	} else {
		value, err = strconv.ParseUint(raw, 10, 32)
	}
	if err != nil {
		return 0, fmt.Errorf("invalid uint32 %q", raw)
	}
	return uint32(value), nil
}

func findNamedFunctionBody(source, name string) (string, []error) {
	header := regexp.MustCompile(`function\s+` + regexp.QuoteMeta(name) + `\s*\(([^)]*)\)\s*\{`)
	loc := header.FindStringIndex(source)
	if loc == nil {
		return "", []error{fmt.Errorf("function %s missing", name)}
	}
	params := header.FindStringSubmatch(source[loc[0]:loc[1]])
	if len(params) == 0 || len(regexp.MustCompile(`\s*,\s*`).Split(strings.TrimSpace(params[1]), -1)) != 3 {
		return "", []error{fmt.Errorf("function %s must take three arguments", name)}
	}
	open := loc[1] - 1
	end, err := matchingBrace(source, open)
	if err != nil {
		return "", []error{err}
	}
	return source[open : end+1], nil
}

func matchingBrace(source string, open int) (int, error) {
	if open < 0 || open >= len(source) || source[open] != '{' {
		return 0, errors.New("opening brace missing")
	}
	depth := 0
	for i := open; i < len(source); i++ {
		switch source[i] {
		case '"', '\'', '`':
			quote := source[i]
			for i++; i < len(source); i++ {
				if source[i] == '\\' {
					i++
					continue
				}
				if source[i] == quote {
					break
				}
			}
		case '/':
			if i+1 < len(source) && source[i+1] == '/' {
				i += 2
				for i < len(source) && source[i] != '\n' {
					i++
				}
				continue
			}
			if i+1 < len(source) && source[i+1] == '*' {
				end := strings.Index(source[i+2:], "*/")
				if end < 0 {
					return 0, errors.New("unterminated block comment")
				}
				i += end + 3
				continue
			}
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return 0, errors.New("unterminated brace block")
}

func lastRegexpIndex(pattern *regexp.Regexp, source string) int {
	matches := pattern.FindAllStringIndex(source, -1)
	if len(matches) == 0 {
		return -1
	}
	return matches[len(matches)-1][0]
}

func compactJS(source string) string {
	return strings.Join(strings.Fields(source), "")
}

func equalUint32s(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
