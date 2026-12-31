package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReloadCompletePair(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	write := func(id int64) []byte {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := x509.Certificate{SerialNumber: big.NewInt(id), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, pub, priv)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
			t.Fatal(err)
		}
		pk, err := x509.MarshalPKCS8PrivateKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}), 0600); err != nil {
			t.Fatal(err)
		}
		return der
	}
	first := write(1)
	loader, err := certificateLoader(cert, key, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cert, []byte("incomplete replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := loader(nil); err != nil || !bytes.Equal(got.Certificate[0], first) {
		t.Fatal("dropped working pair")
	}
	second := write(2)
	if got, err := loader(nil); err != nil || !bytes.Equal(got.Certificate[0], second) {
		t.Fatal("did not reload")
	}
}
