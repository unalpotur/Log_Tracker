package collector

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"logscope/internal/model"
)

func attachKubeEvents(ns string, events []kubeObject, byUID map[string]*kubeTarget, targets []*kubeTarget) {
	parents := map[string]*kubeTarget{}
	containers := map[string]*kubeTarget{}
	for _, t := range targets {
		if t.resource.Kind == "Container" {
			containers[t.resource.UID+"/"+t.resource.Name] = t
		}
		if t.resource.Kind != "Pod" && t.resource.Kind != "Container" {
			for _, l := range t.logs {
				parents[l.uid] = t
			}
		}
	}
	for _, e := range events {
		ref := e.InvolvedObject
		t := byUID[ref.UID]
		if e.Metadata.Namespace != ns || t == nil || e.Metadata.UID == "" || (ref.Namespace != ns && !(ref.Namespace == "" && ref.Kind == "Node" && t.resource.Kind == "Node")) {
			continue
		}
		r := t.resource
		o := model.KubeOrigin{Cluster: r.Cluster, Namespace: ns, Event: true}
		if r.Kind == "Node" {
			o.Namespace = ""
		} else if r.Kind == "Pod" {
			o.WorkloadKind = r.OwnerKind
			o.Workload = r.Owner
			o.Pod = r.Name
			o.PodUID = r.UID
			if _, part, ok := strings.Cut(ref.FieldPath, "{"); ok {
				name := strings.TrimSuffix(part, "}")
				if containers[r.UID+"/"+name] != nil {
					o.Container = name
				}
			}
		} else {
			o.WorkloadKind = r.Kind
			o.Workload = r.Name
		}
		at := e.LastTimestamp
		if at.IsZero() {
			at = e.EventTime
		}
		if at.IsZero() {
			at = e.Metadata.CreationTimestamp
		}
		if e.Series != nil && !e.Series.LastObservedTime.IsZero() {
			at = e.Series.LastObservedTime
			e.Count = e.Series.Count
		}
		if at.IsZero() {
			continue
		}
		level := "info"
		if e.Type == "Warning" {
			level = "warning"
		}
		event := model.Event{UID: fmt.Sprintf("event:%s:%d:%d", e.Metadata.UID, e.Count, at.UnixNano()), Kube: &o, Level: level, At: at.UnixMilli(),
			Message: "Kubernetes olayı · " + e.Reason + " · " + e.Message}
		t.events = append(t.events, event)
		for _, other := range []*kubeTarget{parents[ref.UID], containers[ref.UID+"/"+o.Container]} {
			if other != nil {
				other.events = append(other.events, event)
			}
		}
	}
}

func (k *KubeReader) Read(ctx context.Context, w model.Watch, to int64, emit func(model.Event) error) error {
	if w.Kind != model.Kubernetes && k.host != nil {
		return k.host.Read(ctx, w, to, emit)
	}
	t := k.targets[w.Key]
	if w.Kind != model.Kubernetes || t == nil {
		return errors.New("Kubernetes kimliği yerel envanterde yok")
	}
	for _, event := range t.events {
		if event.At >= w.From && event.At < to {
			if err := emit(event); err != nil {
				return err
			}
		}
	}
	for _, l := range t.logs {
		if !l.previous && !l.current {
			continue
		}
		path := "/api/v1/namespaces/" + t.resource.Namespace + "/pods/" + l.pod
		if l.previous && l.restart > 0 {
			if err := k.readContainer(ctx, path, l, true, w.From, to, emit); err != nil {
				return err
			}
		}
		if l.current {
			if err := k.readContainer(ctx, path, l, false, w.From, to, emit); err != nil {
				return err
			}
		}
	}
	return nil
}

// Pod log URLs are name-based. Recheck the UID and restart generation after
// obtaining the stream, before any event from that stream can be committed.
func (k *KubeReader) verifyPod(ctx context.Context, path string, l kubeLog) error {
	body, err := k.get(ctx, path, nil)
	if err != nil {
		return err
	}
	defer body.Close()
	var p kubeObject
	if err = json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&p); err != nil {
		return errors.New("Pod kimliği doğrulanamadı")
	}
	if p.Metadata.UID == l.uid {
		for _, ss := range [][]kubeStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses, p.Status.EphemeralContainerStatuses} {
			for _, st := range ss {
				if st.Name == l.container && st.RestartCount == l.restart {
					return nil
				}
			}
		}
	}
	return errors.New("Pod veya konteyner değişti, envanter yenileniyor")
}

func (k *KubeReader) readContainer(ctx context.Context, path string, l kubeLog, previous bool, from, to int64, emit func(model.Event) error) error {
	generation := l.restart
	q := url.Values{"container": {l.container}, "sinceTime": {time.UnixMilli(from).UTC().Format(time.RFC3339Nano)}, "timestamps": {"true"}}
	if previous {
		q.Set("previous", "true")
		generation--
	}
	body, err := k.get(ctx, path+"/log", q)
	if previous && (errors.Is(err, errKubeNotFound) || errors.Is(err, errKubeBadRequest)) {
		return nil
	}
	if err != nil {
		return err
	}
	defer body.Close()
	if err = k.verifyPod(ctx, path, l); err != nil {
		return err
	}
	scanner := newLogLines(body, false)
	seen := map[[32]byte]int{}
	var last int64
	for scanner.Scan() {
		stamp, text, ok := strings.Cut(scanner.Text(), " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if !ok || err != nil {
			return errors.New("Kubernetes log zamanı geçersiz")
		}
		ms := at.UnixMilli()
		if ms < from || ms >= to {
			continue
		}
		if last != ms {
			clear(seen)
			last = ms
		}
		sum := sha256.Sum256(append(scanner.Bytes(), scanner.suffix...))
		uid := fmt.Sprintf("k8s:%s:%s:%d:%x:%d", l.uid, l.container, generation, sum, seen[sum])
		seen[sum]++
		e := model.Event{UID: uid, At: ms, Message: strings.ToValidUTF8(text, "�"), Kube: &l.origin}
		if err = emit(e); err != nil {
			return err
		}
	}
	if scanner.Err() != nil {
		return errors.New("Kubernetes log akışı tamamlanamadı")
	}
	return nil
}
