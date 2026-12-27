package wire

// Archive is a bounded JSON line followed by exactly Bytes bytes of tar data.
type Archive struct {
	Root, Path, Digest string
	Bytes              int64
}
