package app

import "douyin/internal/atomicfile"

func writeFileAtomic(_ string, dst string, data []byte) error {
	return atomicfile.Write(dst, data, 0o600)
}
