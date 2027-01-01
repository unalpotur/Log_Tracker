// Package snapshot describes locally verified, automatically managed backups.
package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const Marker = ".logscope-status"

var automatic = regexp.MustCompile(`^daily-[0-9]{8}T[0-9]{6}\.[0-9]{9}Z\.db$`)
var compressed = regexp.MustCompile(`^workspace-[0-9]{8}T[0-9]{6}Z\.db\.zst$`)

type Entry struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
	Size int64  `json:"size"`
}
type Report struct {
	State   string  `json:"state"`
	Attempt int64   `json:"attempt"`
	Copies  []Entry `json:"copies"`
}

// Only exact automatic names are candidates. Manual -backup invocations use
// logscope-* and are never rotated, even if they share the directory.
func list(dir string, external bool) ([]Entry, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := []Entry{}
	for i := len(files) - 1; i >= 0; i-- {
		file := files[i]
		if !automatic.MatchString(file.Name()) && !(external && compressed.MatchString(file.Name())) {
			continue
		}
		info, e := file.Info()
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		result = append(result, Entry{file.Name(), info.ModTime().UnixMilli(), info.Size()})
	}
	return result, nil
}

func Inspect(dir string, at time.Time) *Report {
	if dir == "" {
		return nil
	}
	r := &Report{State: "unavailable", Copies: []Entry{}}
	path := filepath.Join(dir, Marker)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		r.State = "inactive"
		return r
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32 {
		return r
	}
	r.Attempt = info.ModTime().UnixMilli()
	state, err := os.ReadFile(path)
	if err != nil {
		return r
	}
	copies, err := list(dir, true)
	if err != nil {
		return r
	}
	r.Copies = copies
	switch string(state) {
	case "failed", "rotation_failed":
		r.State = string(state)
	case "running":
		r.State = "running"
		if at.Sub(info.ModTime()) > time.Hour {
			r.State = "failed"
		}
	case "verified":
		r.State = "verified"
		if len(copies) == 0 {
			r.State = "missing"
		} else if at.UnixMilli()-copies[0].At > int64(36*time.Hour/time.Millisecond) {
			r.State = "stale"
		}
	}
	return r
}

func Mark(dir, state string) error {
	f, err := os.CreateTemp(dir, ".attempt-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(state)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, Marker))
}

func Rotate(dir, current string, keep int) error {
	copies, err := list(dir, false)
	if err != nil {
		return err
	}
	if keep < 1 || len(copies) == 0 || copies[0].Name != filepath.Base(current) {
		return errors.New("Yedek sırası doğrulanamadı.")
	}
	for _, copy := range copies[min(len(copies), keep):] {
		if err = os.Remove(filepath.Join(dir, copy.Name)); err != nil {
			return err
		}
	}
	return nil
}
