package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.1.0", 0},
		{"v0.1.0", "0.2.0", -1},
		{"0.10.0", "0.9.9", 1},
		{"1.0", "1.0.0", 0},
		{"v1.2.3-beta", "1.2.3", 0},
		{"2", "1.9.9", 1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Fatalf("compareVersions(%q, %q) = %d，期望 %d", c.a, c.b, got, c.want)
		}
	}
}

func TestAssetName(t *testing.T) {
	cases := []struct {
		ver, goos, goarch, want string
	}{
		{"0.1.0", "linux", "amd64", "asmroner_0.1.0_linux_amd64.tar.gz"},
		{"0.1.0", "darwin", "arm64", "asmroner_0.1.0_darwin_arm64.tar.gz"},
		{"0.1.0", "windows", "amd64", "asmroner_0.1.0_windows_amd64.zip"},
	}
	for _, c := range cases {
		if got := assetName(c.ver, c.goos, c.goarch); got != c.want {
			t.Fatalf("assetName() = %q，期望 %q", got, c.want)
		}
	}
}

func TestExtractTarGz(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	content := []byte("#!/bin/sh\necho hi\n")
	if err := tw.WriteHeader(&tar.Header{Name: "asmroner", Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatalf("write header: %v", err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("write body: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	got, err := extractTarGz(buf.Bytes())
	if err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("解压内容不一致")
	}
}

func TestExtractZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("asmroner.exe")
	if err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	content := []byte("MZ")
	if _, err := w.Write(content); err != nil {
		t.Fatalf("write zip entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	got, err := extractZip(buf.Bytes())
	if err != nil {
		t.Fatalf("extractZip: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("解压内容不一致")
	}
}
