package api

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStreamsEndAfterSignOut(t *testing.T) {
	old := streamCheck
	streamCheck = 20 * time.Millisecond
	t.Cleanup(func() { streamCheck = old })
	e := setup(t)
	for _, path := range []string{"/api/events", "/api/instances/s1/logs/stream"} {
		c, _ := e.login(t, "owner")
		ts := httptest.NewServer(e.h)
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.AddCookie(c)
		res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, res, err)
		}
		e.s.Sess.Delete(c.Value)
		if _, err := io.ReadAll(res.Body); err != nil {
			t.Fatalf("%s stayed open: %v", path, err)
		}
		res.Body.Close()
		ts.Close()
	}
}

func TestUploadAndBackupTakeTurns(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	backup, err := e.s.repoLock(ctx, false, false)
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.s.repoLock(ctx, false, false)
	if err != nil {
		t.Fatal("two backups must not block each other")
	}
	other()
	if _, err := e.s.repoLock(ctx, true, false); err == nil {
		t.Fatal("upload started during a backup")
	}
	backup()
	upload, err := e.s.repoLock(ctx, true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer upload()
	if _, err := e.s.repoLock(ctx, false, false); err == nil {
		t.Fatal("backup started during an upload")
	}
}

func TestSyncKeepsDeletedFiles(t *testing.T) {
	e := setup(t)
	if a := strings.Join(e.s.syncArgs("/r", "google"), " "); !strings.Contains(a, "--backup-dir google:mcpanel-backup-removed/") {
		t.Fatal(a)
	}
	if a := strings.Join(e.s.syncArgs("/r", "b2"), " "); strings.Contains(a, "--backup-dir") || !strings.Contains(a, "--b2-hard-delete=false") {
		t.Fatal(a)
	}
}

// A slow export upload must survive the server's short read limit.
func TestSlowExportUploadIsNotCutOff(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	ts := httptest.NewUnstartedServer(e.h)
	ts.Config.ReadTimeout = 300 * time.Millisecond
	ts.Start()
	defer ts.Close()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, _ := mw.CreateFormFile("file", "x.zip")
		part.Write([]byte("start"))
		time.Sleep(900 * time.Millisecond)
		part.Write([]byte("end"))
		mw.Close()
		pw.Close()
	}()
	req, _ := http.NewRequest("POST", ts.URL+"/api/instances/s1/registry/export", pr)
	req.AddCookie(c)
	req.Header.Set("X-CSRF-Token", csrf)
	req.Header.Set("Origin", ts.URL)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	// The bytes are not a real zip; only an interrupted upload is a failure here.
	if res.StatusCode == 401 || res.StatusCode == 403 || strings.Contains(string(body), "interrupted") || strings.Contains(string(body), "invalid upload") {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
}
