//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.

package storage

import (
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"ragflow/internal/server/config"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
)

func TestNewMinioTransport_SecureWithVerify(t *testing.T) {
	cfg := config.MinioConfig{
		Secure: true,
		Verify: true,
	}

	transport, err := newMinioTransport(cfg)
	if err != nil {
		t.Fatalf("unexpected error creating minio transport: %v", err)
	}
	if transport == nil {
		t.Fatal("expected non-nil transport")
	}

	if transport.MaxIdleConnsPerHost != 16 {
		t.Errorf("expected MaxIdleConnsPerHost to be 16, got %d", transport.MaxIdleConnsPerHost)
	}
	if transport.MaxIdleConns != 256 {
		t.Errorf("expected MaxIdleConns to be 256, got %d", transport.MaxIdleConns)
	}
	if !transport.DisableCompression {
		t.Error("expected DisableCompression to be true")
	}
	if transport.IdleConnTimeout != time.Minute {
		t.Errorf("expected IdleConnTimeout to be 1m, got %v", transport.IdleConnTimeout)
	}
	if transport.TLSClientConfig == nil {
		t.Fatal("expected non-nil TLSClientConfig when Secure is true")
	}
	if transport.TLSClientConfig.InsecureSkipVerify {
		t.Error("expected InsecureSkipVerify to be false when Verify is true")
	}
	if transport.TLSClientConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("expected TLS MinVersion to be TLS 1.2, got %x", transport.TLSClientConfig.MinVersion)
	}
}

func TestNewMinioTransport_SecureSkipVerify(t *testing.T) {
	cfg := config.MinioConfig{
		Secure: true,
		Verify: false,
	}

	transport, err := newMinioTransport(cfg)
	if err != nil {
		t.Fatalf("unexpected error creating minio transport: %v", err)
	}
	if transport == nil {
		t.Fatal("expected non-nil transport")
	}

	if transport.MaxIdleConnsPerHost != 16 {
		t.Errorf("expected MaxIdleConnsPerHost to be 16, got %d", transport.MaxIdleConnsPerHost)
	}
	if transport.TLSClientConfig == nil {
		t.Fatal("expected non-nil TLSClientConfig when Secure is true")
	}
	if !transport.TLSClientConfig.InsecureSkipVerify {
		t.Error("expected InsecureSkipVerify to be true when Verify is false")
	}
}

func TestNewMinioTransport_Insecure(t *testing.T) {
	cfg := config.MinioConfig{
		Secure: false,
	}

	transport, err := newMinioTransport(cfg)
	if err != nil {
		t.Fatalf("unexpected error creating minio transport: %v", err)
	}
	if transport == nil {
		t.Fatal("expected non-nil transport")
	}

	if transport.MaxIdleConnsPerHost != 16 {
		t.Errorf("expected MaxIdleConnsPerHost to be 16, got %d", transport.MaxIdleConnsPerHost)
	}
	if transport.MaxIdleConns != 256 {
		t.Errorf("expected MaxIdleConns to be 256, got %d", transport.MaxIdleConns)
	}
	if !transport.DisableCompression {
		t.Error("expected DisableCompression to be true")
	}
}

func TestNewMinioStorage_InitializesClientWithTransport(t *testing.T) {
	cfg := config.MinioConfig{
		Host:     "localhost:9000",
		User:     "minioadmin",
		Password: "minioadmin",
		Secure:   true,
		Verify:   false,
	}

	storage, err := NewMinioStorage(cfg)
	if err != nil {
		t.Fatalf("unexpected error creating MinioStorage: %v", err)
	}
	if storage == nil || storage.client == nil {
		t.Fatal("expected non-nil storage and client")
	}
}

func TestMinioPutReportsLowDiskSpace(t *testing.T) {
	const message = "Storage backend has reached its minimum free drive threshold. Please delete a few objects to proceed."
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/test-bucket/dataset/chunk-image" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusInsufficientStorage)
		_, _ = io.WriteString(w, "<Error><Code>XMinioStorageFull</Code><Message>"+message+"</Message></Error>")
	}))
	defer server.Close()

	store, err := NewMinioStorage(config.MinioConfig{
		Host: strings.TrimPrefix(server.URL, "http://"), Bucket: "test-bucket",
		Region: "us-east-1", User: "test-access", Password: "test-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	err = store.Put(t.Context(), "dataset", "chunk-image", []byte("image"))
	var response minio.ErrorResponse
	if !errors.As(err, &response) || response.Code != "XMinioStorageFull" {
		t.Fatalf("expected wrapped MinIO storage error, got %v", err)
	}
	for _, want := range []string{"MinIO 存储磁盘空间不足", "XMinioStorageFull", message} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in error %q", want, err)
		}
	}
}

func TestMinioSeekablePreview(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/test-bucket/dataset/year.pdf" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Method == http.MethodGet && r.Header.Get("Range") != "bytes=6-" {
			t.Errorf("unexpected range %q", r.Header.Get("Range"))
		}
		w.Header().Set("ETag", `"example"`)
		http.ServeContent(w, r, "year.pdf", time.Unix(100, 0), strings.NewReader("0123456789"))
	}))
	defer server.Close()
	store, err := NewMinioStorage(config.MinioConfig{
		Host: strings.TrimPrefix(server.URL, "http://"), Bucket: "test-bucket", Region: "us-east-1", User: "test-access", Password: "test-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	reader, size, err := store.OpenSeekable(t.Context(), "dataset", "year.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	req := httptest.NewRequest(http.MethodGet, "/preview", nil)
	req.Header.Set("Range", "bytes=6-8")
	w := httptest.NewRecorder()
	http.ServeContent(w, req, "year.pdf", time.Time{}, reader)
	if size != 10 || w.Code != http.StatusPartialContent || w.Body.String() != "678" {
		t.Fatalf("size=%d status=%d body=%q", size, w.Code, w.Body.String())
	}
}
