package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 2 && args[0] == "keygen":
		err = keygen(filepath.Clean(args[1]))
	case len(args) == 4 && args[0] == "sign":
		err = sign(args[1], filepath.Clean(args[2]), args[3])
	default:
		log.Fatal("usage: go run tools/feed.go keygen /absolute/path/to/key\n       go run tools/feed.go sign INPUT.ipk /absolute/path/to/key OUTPUT_DIR")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func checkKeyPath(path string) error {
	_, source, _, _ := runtime.Caller(0)
	if !filepath.IsAbs(path) || !filepath.IsAbs(source) {
		return errors.New("run go run tools/feed.go with an absolute key path outside the checkout")
	}
	root, err := os.Stat(filepath.Dir(filepath.Dir(source)))
	if err != nil {
		return err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	for ; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if os.SameFile(root, info) {
			return errors.New("keep the signing key outside the checkout")
		}
	}
	return nil
}

func writeNew(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func armor(label string, fingerprint, record []byte) []byte {
	return []byte(fmt.Sprintf("untrusted comment: %s %x\n%s\n", label, fingerprint, base64.StdEncoding.EncodeToString(record)))
}

// usign's unencrypted secret record: EdBK, zero rounds, salt, checksum, fingerprint, seed and public key.
func keygen(path string) error {
	if err := checkKeyPath(path); err != nil {
		return err
	}
	record := make([]byte, 104)
	copy(record, "EdBK")
	if _, err := rand.Read(record[8:72]); err != nil {
		return err
	}
	seed := record[40:72]
	seed[0] &= 248
	seed[31] = seed[31]&127 | 64
	copy(record[40:], ed25519.NewKeyFromSeed(seed))
	checksum := sha512.Sum512(record[40:])
	copy(record[24:32], checksum[:8])
	return writeNew(path, armor("private key", record[32:40], record), 0600)
}

func loadKey(path string) ([]byte, ed25519.PrivateKey, error) {
	if err := checkKeyPath(path); err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, nil, errors.New("use a regular signing key file with permissions 0600")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	_, encoded, _ := strings.Cut(string(data), "\n")
	record, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(record) != 104 || string(record[:8]) != "EdBK\x00\x00\x00\x00" {
		return nil, nil, errors.New("expected an unencrypted usign secret key")
	}
	key := ed25519.NewKeyFromSeed(record[40:72])
	checksum := sha512.Sum512(key)
	if !bytes.Equal(record[24:32], checksum[:8]) || !bytes.Equal(record[40:], key) {
		return nil, nil, errors.New("invalid usign key checksum or public key")
	}
	return record[32:40], key, nil
}

func member(archive []byte, name string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
		if h.Name == name && h.Typeflag == tar.TypeReg {
			return io.ReadAll(tr)
		}
	}
}

func index(name string, ipk []byte) ([]byte, error) {
	archive, err := member(ipk, "./control.tar.gz")
	if err != nil {
		return nil, err
	}
	control, err := member(archive, "./control")
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for _, line := range strings.Split(strings.TrimSpace(string(control)), "\n") {
		field, _, _ := strings.Cut(line, ":")
		switch field {
		case "Maintainer", "Source":
			continue
		case "Description":
			fmt.Fprintf(&buf, "Filename: %s\nSize: %d\nSHA256sum: %x\n", name, len(ipk), sha256.Sum256(ipk))
		case "Filename", "Size", "SHA256sum", "":
			return nil, errors.New("invalid package control data")
		}
		fmt.Fprintln(&buf, line)
	}
	if !bytes.HasPrefix(control, []byte("Package: ")) || !bytes.Contains(control, []byte("\nDescription: ")) {
		return nil, errors.New("missing package name or description")
	}
	buf.WriteByte('\n')
	// Match OpenWrt 23.05 package/Makefile padding for older usign SHA-512 implementations.
	switch (64 + buf.Len()) % 128 {
	case 110, 111:
		buf.WriteString("\n\n")
	}
	return buf.Bytes(), nil
}

func sign(input, path, out string) error {
	name := filepath.Base(input)
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*\.ipk$`).MatchString(name) {
		return errors.New("expected an .ipk filename from build.py")
	}
	fingerprint, key, err := loadKey(path)
	if err != nil {
		return err
	}
	ipk, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	packages, err := index(name, ipk)
	if err != nil {
		return err
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(packages); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("use an empty output directory")
	}
	header := append([]byte("Ed"), fingerprint...)
	files := map[string][]byte{
		name:            ipk,
		"Packages":      packages,
		"Packages.gz":   compressed.Bytes(),
		"Packages.sig":  armor("signed by key", fingerprint, append(header, ed25519.Sign(key, packages)...)),
		"autosocks.pub": armor("public key", fingerprint, append(header, key[ed25519.SeedSize:]...)),
	}
	for filename, data := range files {
		if err := writeNew(filepath.Join(out, filename), data, 0644); err != nil {
			return err
		}
	}
	fmt.Printf("Signed %s with key %x\n", name, fingerprint)
	return nil
}
