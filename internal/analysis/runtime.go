package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

// Model identifiers are basenames from the local catalogue, never paths or URLs.
var modelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,119}\.gguf$`)

func ValidModel(name string) bool { return modelName.MatchString(name) }

type Selection struct {
	Mode    string `json:"mode"`
	Model   string `json:"model"`
	Version int64  `json:"version"`
}

func (s Selection) Valid() bool {
	return (s.Mode == "auto" || s.Mode == "gpu" || s.Mode == "cpu") && ValidModel(s.Model) && s.Version > 0
}

type LocalModel struct {
	Name    string `json:"name"`
	Bytes   int64  `json:"bytes"`
	MinAuto int64  `json:"minAuto"`
	MinGPU  int64  `json:"minGPU"`
}

type Card struct {
	Name  string `json:"name"`
	Total int64  `json:"total"`
	Free  int64  `json:"free"`
}

type Execution struct {
	Device   string `json:"device"`
	Model    string `json:"model"`
	Fallback string `json:"fallback,omitempty"`
	Duration int64  `json:"durationMs"`
}

type Runtime struct {
	State     string       `json:"state"`
	Selection *Selection   `json:"selection,omitempty"`
	Models    []LocalModel `json:"models,omitempty"`
	Device    string       `json:"device,omitempty"`
	GPU       *Card        `json:"gpu,omitempty"`
	RAM       *int64       `json:"ram,omitempty"`
	VRAM      *int64       `json:"vram,omitempty"`
	Last      *Execution   `json:"last,omitempty"`
}

var (
	ErrConflict    = errors.New("selection changed or inference busy")
	ErrSelection   = errors.New("unknown model or device")
	ErrUnavailable = errors.New("model management unavailable")
)

// Runtime uses the same private, peer-checked channel as the inference client.
// Older llama-server installations can still analyze records without management.
func (a *Analyzer) Runtime(ctx context.Context, change *Selection) (Runtime, error) {
	if a.client == nil {
		if change != nil {
			return Runtime{}, ErrUnavailable
		}
		return Runtime{State: a.disabled}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	method := http.MethodGet
	var body io.Reader
	if change != nil {
		if !change.Valid() {
			return Runtime{}, ErrSelection
		}
		method = http.MethodPut
		b, err := json.Marshal(change)
		if err != nil {
			return Runtime{}, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost/logscope/runtime", body)
	if err != nil {
		return Runtime{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return Runtime{}, ErrUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 400:
		return Runtime{}, ErrSelection
	case 409:
		return Runtime{}, ErrConflict
	case 404, 405:
		if change == nil {
			return Runtime{State: "external"}, nil
		}
		return Runtime{}, ErrUnavailable
	case 200:
	default:
		return Runtime{}, ErrUnavailable
	}
	var status Runtime
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&status) != nil || status.Selection == nil || !status.Selection.Valid() {
		return Runtime{}, ErrUnavailable
	}
	return status, nil
}

func execution(res *http.Response, started time.Time) *Execution {
	device, model := res.Header.Get("X-Logscope-Device"), res.Header.Get("X-Logscope-Model")
	if !ValidModel(model) || (device != "cpu" && device != "gpu") {
		return nil
	}
	info := &Execution{Device: device, Model: model, Duration: time.Since(started).Milliseconds()}
	switch why := res.Header.Get("X-Logscope-Fallback"); why {
	case "no_gpu", "memory", "cuda":
		info.Fallback = why
	}
	return info
}
