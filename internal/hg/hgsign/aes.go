package hgsign

import "encoding/binary"

type aesV3 struct {
	box   []byte
	con2  [4]int
	order [16]int
	keys  [12][4]byte
}

func expandAESWith(key []byte, init uint32, box []byte) [12][4]byte {
	initial := make([]byte, 0, 16)
	var le [4]byte
	binary.LittleEndian.PutUint32(le[:], init)
	for i := 0; i < 4; i++ {
		initial = append(initial, le[:]...)
	}
	expanded := xorBytes(initial, key)
	expanded = append(expanded, make([]byte, 32)...)
	rounds := uint32(8)
	for i := 4; i < 12; i++ {
		at := 4 * (i - 1)
		a, b, c, d := expanded[at], expanded[at+1], expanded[at+2], expanded[at+3]
		if i&3 == 0 {
			t := ((init >> (rounds & 24)) ^ uint32(box[b])) & 255
			b = box[c]
			c = box[d]
			d = box[a]
			a = byte(t)
		}
		rounds += 2
		expanded[at+4] = a ^ expanded[at-12]
		expanded[at+5] = b ^ expanded[at-11]
		expanded[at+6] = c ^ expanded[at-10]
		expanded[at+7] = d ^ expanded[at-9]
	}
	var keys [12][4]byte
	for i := range keys {
		copy(keys[i][:], expanded[i*4:i*4+4])
	}
	return keys
}

func xorBytes(a, b []byte) []byte {
	out := append([]byte{}, a...)
	for i := range out {
		out[i] ^= b[i%len(b)]
	}
	return out
}

func addCon(state *[4][4]byte, keys [][4]byte, con2 [4]int) {
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			state[i][j] ^= keys[i][con2[j]]
		}
	}
}

func (a aesV3) sub(state *[4][4]byte) {
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			state[i][j] = a.box[state[i][j]]
		}
	}
	old := *state
	for i := 0; i < 4; i++ {
		state[i] = old[a.con2[i]]
	}
}

func (a aesV3) shift(state *[4][4]byte) {
	var flat [16]byte
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			flat[i*4+j] = state[i][j]
		}
	}
	for i := 0; i < 16; i++ {
		state[i/4][i%4] = flat[a.order[i]]
	}
}

func shiftCon(state *[4][4]byte, con2 [4]int) {
	old := *state
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			state[i][j] = old[i][con2[j]]
		}
	}
}

func mixColumns(state *[4][4]byte) {
	xt := func(x byte) byte {
		v := x << 1
		if x&128 != 0 {
			v ^= 0x1b
		}
		return v
	}
	for i := 0; i < 4; i++ {
		t := state[0][i] ^ state[1][i] ^ state[2][i] ^ state[3][i]
		u := state[0][i]
		state[0][i] ^= t ^ xt(state[0][i]^state[1][i])
		state[1][i] ^= t ^ xt(state[1][i]^state[2][i])
		state[2][i] ^= t ^ xt(state[2][i]^state[3][i])
		state[3][i] ^= t ^ xt(state[3][i]^u)
	}
}

func (a aesV3) block(value []byte) []byte {
	var state [4][4]byte
	for i := 0; i < 4; i++ {
		copy(state[i][:], value[i*4:i*4+4])
	}
	keys := a.keys[:]
	addCon(&state, keys[0:4], a.con2)
	for i := 1; i < 3; i++ {
		a.sub(&state)
		a.shift(&state)
		if i == 1 {
			shiftCon(&state, a.con2)
			mixColumns(&state)
		}
		addCon(&state, keys[i*4:i*4+4], a.con2)
	}
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			state[i][j] ^= keys[4+i][j]
		}
	}
	out := make([]byte, 0, 16)
	for i := 0; i < 4; i++ {
		out = append(out, state[i][:]...)
	}
	return out
}
