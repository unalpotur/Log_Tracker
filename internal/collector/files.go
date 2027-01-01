package collector

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
	"logscope/internal/model"
)

// The API can select an advertised key but cannot supply a path to open.
func (c *Client) AllowFiles(raw string) error {
	if raw == "" {
		return nil
	}
	var paths []string
	if json.Unmarshal([]byte(raw), &paths) != nil || paths == nil || len(paths) > 64 {
		return errors.New("LOGSCOPE_LOG_FILES en fazla 64 tam dosya yolundan oluşan JSON dizisi olmalı")
	}
	allowed := map[string]bool{}
	for _, p := range paths {
		if !filepath.IsAbs(p) || p != filepath.Clean(p) || len(p) > 512 || strings.ContainsAny(p, "*?[]\x00\n\r\t") || !strings.HasSuffix(p, ".log") || allowed[p] {
			return errors.New("benzersiz, mutlak .log yolları gerekli")
		}
		allowed[p] = true
	}
	c.files = allowed
	return nil
}

func openLog(path string) (*os.File, os.FileInfo, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NONBLOCK | unix.O_NOCTTY,
		Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, errors.New("normal bir log dosyası gerekli")
	}
	return f, info, nil
}

func (c *Client) discoverFiles(inv *model.Inventory) {
	for path := range c.files {
		entry := model.Source{Kind: "file", Key: path, Name: filepath.Base(path), Detail: path, State: "running"}
		if f, _, err := openLog(path); err != nil {
			entry.State = "failed"
		} else {
			f.Close()
		}
		inv.Sources = append(inv.Sources, entry)
	}
}

type filePosition struct {
	Device, Inode      uint64
	Offset, Generation int64
	Anchor             string
	Skip               bool
}

func cursorFor(info os.FileInfo, generation int64) filePosition {
	st := info.Sys().(*syscall.Stat_t)
	return filePosition{Device: uint64(st.Dev), Inode: st.Ino, Generation: generation}
}
func anchor(f *os.File, offset int64) (string, error) {
	var buf [64]byte
	n := min(offset, int64(len(buf)))
	if _, err := f.ReadAt(buf[:n], offset-n); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(buf[:n])), nil
}
func (pos filePosition) matches(f *os.File, info os.FileInfo) bool {
	st := info.Sys().(*syscall.Stat_t)
	if pos.Device != uint64(st.Dev) || pos.Inode != st.Ino || pos.Offset < 0 || pos.Offset > info.Size() {
		return false
	}
	digest, err := anchor(f, pos.Offset)
	return err == nil && digest == pos.Anchor
}

// A collection owns its reader. No shared mutable position between workers.
type fileWindow struct {
	SourceReader
	next string
}

func (r *fileWindow) Read(ctx context.Context, w model.Watch, to int64, emit func(model.Event) error) error {
	var pos filePosition
	if w.FilePosition != "" && json.Unmarshal([]byte(w.FilePosition), &pos) != nil {
		return errors.New("dosya okuma konumu geçersiz")
	}
	f, info, err := openLog(w.Key)
	if err != nil {
		return fmt.Errorf("log dosyası açılamadı: %w", err)
	}
	defer f.Close()
	initial := w.FilePosition == ""
	rotated := false
	if initial {
		pos = cursorFor(info, w.From)
		pos.Offset = info.Size()
		if pos.Offset > 0 {
			var tail [1]byte
			if _, err = f.ReadAt(tail[:], pos.Offset-1); err != nil {
				return err
			}
			pos.Skip = tail[0] != '\n'
		}
	} else if !pos.matches(f, info) {
		// Only drain .1 if it is the previously opened file, with matching bytes.
		prev, old, e := openLog(w.Key + ".1")
		if e == nil {
			defer prev.Close()
			if pos.matches(prev, old) && pos.Offset < old.Size() {
				f, info = prev, old
				rotated = true
			}
		}
		if !rotated {
			pos = cursorFor(info, w.From)
		}
	}
	// Stop at the observed EOF. An unterminated line stays behind the cursor
	// until its newline arrives. Bound memory and work even on malformed input.
	const maxLine = 2 << 20
	if pos.Offset < info.Size() {
		reader := bufio.NewReaderSize(io.NewSectionReader(f, pos.Offset, info.Size()-pos.Offset), maxLine)
		start := pos.Offset
		for lines := 0; lines < 500 && pos.Offset-start < 4<<20; lines++ {
			if err = ctx.Err(); err != nil {
				return err
			}
			raw, readErr := reader.ReadSlice('\n')
			long := readErr == bufio.ErrBufferFull
			if readErr == io.EOF && (!rotated || len(raw) == 0) {
				break
			}
			if readErr != nil && !long && readErr != io.EOF {
				return readErr
			}
			offset := pos.Offset
			pos.Offset += int64(len(raw))
			skip := pos.Skip
			pos.Skip = long
			if skip {
				continue
			}
			line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
			if long {
				line += cutMark
			}
			if line == "" {
				continue
			}
			ev := model.Event{UID: fmt.Sprintf("file:%d:%d:%d:%d", pos.Device, pos.Inode, pos.Generation, offset), At: to - 1, Message: strings.ToValidUTF8(line, "�")}
			if err = emit(ev); err != nil {
				return err
			}
		}
	}
	if pos.Anchor, err = anchor(f, pos.Offset); err != nil {
		return err
	}
	encoded, err := json.Marshal(pos)
	r.next = string(encoded)
	return err
}
