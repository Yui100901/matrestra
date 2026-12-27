package target

import "unicode/utf8"

// Capture keeps just one byte past the display limit but continues draining
// the pipe. A verbose child must never stall waiting for a reader.
const LogLimit = 16 << 10

type Capture []byte

func (w *Capture) Write(p []byte) (int, error) {
	*w = append(*w, p[:min(len(p), LogLimit+1-len(*w))]...)
	return len(p), nil
}

// Text never exposes a partial or malformed stream.
func (data Capture) Text() string {
	if len(data) > LogLimit {
		return "[输出超限]"
	}
	if !utf8.Valid(data) {
		return "[已脱敏]"
	}
	return string(data)
}
