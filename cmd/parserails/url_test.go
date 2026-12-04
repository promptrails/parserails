package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsURLAndInputName(t *testing.T) {
	if !isURL("https://x.com/a.html") || isURL("/local/file.pdf") || isURL("-") {
		t.Error("isURL wrong")
	}
	if inputName("https://x.com/dir/page.html?q=1") != "/dir/page.html" {
		t.Errorf("inputName(url) = %q", inputName("https://x.com/dir/page.html?q=1"))
	}
}

func TestFetchURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); !strings.Contains(ua, "parserails") {
			t.Errorf("User-Agent = %q", ua)
		}
		_, _ = w.Write([]byte("<html><body><p>hi</p></body></html>"))
	}))
	defer srv.Close()

	data, err := fetchURL(srv.URL)
	if err != nil {
		t.Fatalf("fetchURL: %v", err)
	}
	if !strings.Contains(string(data), "hi") {
		t.Errorf("body = %q", data)
	}
}

func TestFetchURLRejectsNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	if _, err := fetchURL(srv.URL); err == nil {
		t.Error("a 404 should error")
	}
}
