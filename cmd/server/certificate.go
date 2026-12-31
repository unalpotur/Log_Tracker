package main

import (
	"crypto/tls"
	"log"
	"sync"
	"time"
)

// Validate a complete pair before replacing it. A partial deployment must
// never interrupt existing sessions or discard the last known working pair.
func certificateLoader(cert, key string, interval time.Duration) (func(*tls.ClientHelloInfo) (*tls.Certificate, error), error) {
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var check time.Time
	current := &pair
	return func(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if !now.Before(check) {
			check = now.Add(interval)
			next, err := tls.LoadX509KeyPair(cert, key)
			if err == nil && next.Leaf != nil && !now.Before(next.Leaf.NotBefore) && now.Before(next.Leaf.NotAfter) {
				current = &next
			} else {
				log.Print("Yeni TLS sertifikası doğrulanamadı. Son geçerli çift kullanılıyor.")
			}
		}
		return current, nil
	}, nil
}
