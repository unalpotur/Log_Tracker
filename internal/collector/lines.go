package collector

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const maxLogLine = 2 << 20
const cutMark = " … [uzun satır kesildi]"

// Limit memory independently of the length of a physical line. Include a
// digest of discarded bytes in the deduplication key, never in the message.
type logLines struct {
	input   *bufio.Reader
	journal bool
	line    []byte
	err     error
	suffix  string
}

func newLogLines(input io.Reader, journal bool) *logLines {
	return &logLines{input: bufio.NewReaderSize(input, 64<<10), journal: journal}
}
func (s *logLines) Err() error    { return s.err }
func (s *logLines) Bytes() []byte { return s.line }
func (s *logLines) Text() string  { return string(s.line) }
func (s *logLines) Scan() bool {
	s.line = s.line[:0]
	s.suffix = ""
	var large *journalCut
	var overflow bool
	hash := sha256.New()
	for {
		part, err := s.input.ReadSlice('\n')
		more := errors.Is(err, bufio.ErrBufferFull)
		if !more && err != nil && err != io.EOF {
			s.err = err
			return false
		}
		if !more {
			part = bytes.TrimSuffix(part, []byte("\n"))
			part = bytes.TrimSuffix(part, []byte("\r"))
		}
		if !overflow && len(s.line)+len(part) > maxLogLine {
			overflow = true
			hash.Write(s.line)
			if s.journal {
				large = &journalCut{}
				large.feed(s.line)
			}
		}
		if overflow {
			hash.Write(part)
			if large != nil {
				large.feed(part)
			}
		} else {
			s.line = append(s.line, part...)
		}
		if more {
			continue
		}
		if overflow {
			if large != nil {
				s.line = large.data
			} else {
				s.suffix = fmt.Sprintf(":%x", hash.Sum(nil))
				s.line = append([]byte(strings.ToValidUTF8(string(s.line[:512<<10]), "�")), cutMark...)
			}
		}
		return err != io.EOF || len(s.line) > 0
	}
}

// journalctl emits the cursor and timestamp before or after MESSAGE. Keep
// both ends of the record and skip the remainder of an oversized JSON value.
// Non-printable journald messages are encoded as byte arrays.
var journalMessage = regexp.MustCompile(`(?:^|[,{])\s*"MESSAGE"\s*:\s*["\[]`)

type journalCut struct {
	data        []byte
	end         byte
	escape      bool
	unicodeLeft int
	closed      bool
}

func (j *journalCut) feed(chunk []byte) {
	if len(j.data) > maxLogLine {
		return
	}
	if len(j.data) == 0 {
		m := journalMessage.FindIndex(chunk)
		if m == nil {
			j.data = append(j.data, chunk...)
			return
		}
		j.data = append(j.data, chunk[:m[1]-1]...)
		j.data = append(j.data, '"')
		j.end = '"'
		if chunk[m[1]-1] == '[' {
			j.end = ']'
		}
		chunk = chunk[m[1]:]
	}
	if j.end == 0 {
		j.data = append(j.data, chunk...)
		return
	}
	for i, c := range chunk {
		if !j.escape && c == j.end {
			j.data = append(j.data, cutMark...)
			j.data = append(j.data, '"')
			j.data = append(j.data, chunk[i+1:]...)
			j.end = 0
			return
		}
		if len(j.data) >= 512<<10 && j.unicodeLeft == 0 && !j.escape && (c&0xc0) != 0x80 {
			j.closed = true
		}
		if j.end == '"' && !j.closed {
			j.data = append(j.data, c)
		}
		if j.unicodeLeft > 0 {
			j.unicodeLeft--
		} else if j.escape && c == 'u' {
			j.unicodeLeft = 4
		}
		j.escape = !j.escape && c == '\\'
	}
}
