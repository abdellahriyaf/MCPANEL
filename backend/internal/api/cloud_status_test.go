package api

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"mcpanel/internal/config"
)

func writeTestRepo(t *testing.T, root string) string {
	t.Helper()
	repo := filepath.Join(root, "repo")
	for rel, data := range map[string]string{
		"config":        `{"version":2}`,
		"keys/abc":      "key",
		"data/00/pack":  "data",
		"snapshots/def": `{"id":"def"}`,
	} {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func writeFakeRclone(t *testing.T, root, script string) {
	t.Helper()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rclone"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// prepareCloudUpload gives a test server a valid local repository, a fake
// restic that succeeds, and the fake rclone script.
func prepareCloudUpload(t *testing.T, s *Server, root, rcloneScript string) {
	t.Helper()
	s.Cfg.ResticRepository = writeTestRepo(t, root)
	writeFakeRclone(t, root, rcloneScript)
	restic := filepath.Join(root, "bin", "restic")
	if err := os.WriteFile(restic, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pass := filepath.Join(root, "restic-password")
	if err := os.WriteFile(pass, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Cfg.ResticBinary, s.Cfg.ResticPasswordFile = restic, pass
}

func waitCloudIdle(t *testing.T, s *Server) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for s.CloudJobRunning() {
		if time.Now().After(deadline) {
			t.Fatal("cloud upload did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// CloudJobRunning turns false just before the job writes its audit line and
	// cloud.last. Wait for the job goroutine itself so checks right after this
	// helper are not racing it (seen under -race).
	s.WaitCloudJobs()
}

func TestCloudUploadRecordsEachServiceAndSurvivesRestart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as fake rclone and restic")
	}
	e := setup(t)
	resetCloudState()
	t.Cleanup(resetCloudState)
	root := t.TempDir()
	prepareCloudUpload(t, e.s, root, `case "$*" in
  *"mega:mcpanel-backup"*) exit 1 ;;
esac
exit 0
`)
	conf := "[google]\ntype = drive\ntoken = {}\n\n[mega]\ntype = mega\nuser = a@b.c\npass = hidden\n"
	if err := os.WriteFile(e.s.rcloneConf(), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.s.cloudUpload(); err != nil {
		t.Fatal(err)
	}
	waitCloudIdle(t, e.s)

	cloudMu.Lock()
	result := cloudState.Result
	cloudMu.Unlock()
	if result != "upload failed: mega" {
		t.Fatalf("overall result %q", result)
	}
	services, err := e.s.cloudStatusFor([]string{"google", "mega"})
	if err != nil {
		t.Fatal(err)
	}
	ok, failed := services["google"], services["mega"]
	if ok.Result != cloudResultOK || ok.LastSuccess == "" || ok.LastTry != ok.LastSuccess {
		t.Fatalf("google status: %+v", ok)
	}
	if failed.Result != cloudResultFailed || failed.LastTry == "" || failed.LastSuccess != "" {
		t.Fatalf("mega status: %+v", failed)
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.DataDir, "cloud.last")); !os.IsNotExist(err) {
		t.Fatalf("cloud.last written after a failed upload: %v", err)
	}
	// A failed try never becomes the success time.
	if _, err := time.Parse(time.RFC3339, ok.LastSuccess); err != nil {
		t.Fatal(err)
	}

	// A fresh server reading the same data folder has the same history.
	fresh := &Server{Cfg: &config.Config{DataDir: e.s.Cfg.DataDir}}
	again, err := fresh.cloudStatusFor([]string{"google", "mega"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(services, again) {
		t.Fatalf("history changed across restart:\n%+v\n%+v", services, again)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "js" {
		fi, err := os.Stat(fresh.cloudStatusFile())
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("history file mode %o", fi.Mode().Perm())
		}
	}
}

func TestCloudUploadSkipsServiceSwitchedOffDuringRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as fake rclone and restic")
	}
	e := setup(t)
	resetCloudState()
	t.Cleanup(resetCloudState)
	root := t.TempDir()
	started := filepath.Join(root, "started")
	release := filepath.Join(root, "release")
	prepareCloudUpload(t, e.s, root, `case "$*" in
  *" sync "*google:mcpanel-backup*)
    touch '`+started+`'
    i=0
    while [ ! -f '`+release+`' ] && [ $i -lt 1000 ]; do sleep 0.02; i=$((i+1)); done
    ;;
esac
exit 0
`)
	t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o600) })
	conf := "[google]\ntype = drive\ntoken = {}\n\n[mega]\ntype = mega\nuser = a@b.c\npass = hidden\n"
	if err := os.WriteFile(e.s.rcloneConf(), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	oldSuccess := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := e.s.recordCloudStatus("mega", cloudResultOK, oldSuccess); err != nil {
		t.Fatal(err)
	}
	if err := e.s.cloudUpload(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("google sync did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := e.s.setCloudOff("mega", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitCloudIdle(t, e.s)

	cloudMu.Lock()
	result := cloudState.Result
	cloudMu.Unlock()
	if result != "ok" {
		t.Fatalf("overall result %q, want ok because google was sent", result)
	}
	services, err := e.s.cloudStatusFor([]string{"google", "mega"})
	if err != nil {
		t.Fatal(err)
	}
	if g := services["google"]; g.Result != cloudResultOK || g.LastSuccess == "" {
		t.Fatalf("google status: %+v", g)
	}
	m := services["mega"]
	if m.Result != cloudResultSkipped {
		t.Fatalf("mega status: %+v", m)
	}
	if m.LastSuccess != oldSuccess.Format(time.RFC3339) {
		t.Fatalf("skipped try moved mega success time: %+v", m)
	}
	if m.LastTry == oldSuccess.Format(time.RFC3339) || m.LastTry == "" {
		t.Fatalf("skipped try did not record its time: %+v", m)
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.DataDir, "cloud.last")); err != nil {
		t.Fatalf("cloud.last not written after a successful upload: %v", err)
	}
}

func TestCloudUploadAllOffDuringRunIsNotOkOrDailyMark(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses shell scripts as fake rclone and restic")
	}
	e := setup(t)
	resetCloudState()
	t.Cleanup(resetCloudState)
	root := t.TempDir()
	started := filepath.Join(root, "started")
	release := filepath.Join(root, "release")
	t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o600) })
	prepareCloudUpload(t, e.s, root, "exit 0\n")
	script := "#!/bin/sh\ntouch '" + started + "'\ni=0\nwhile [ ! -f '" + release + "' ] && [ $i -lt 1000 ]; do sleep 0.02; i=$((i+1)); done\nexit 0\n"
	if err := os.WriteFile(filepath.Join(root, "bin", "restic"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	conf := "[google]\ntype = drive\ntoken = {}\n\n[mega]\ntype = mega\nuser = a@b.c\npass = hidden\n"
	if err := os.WriteFile(e.s.rcloneConf(), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	oldSuccess := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, name := range []string{"google", "mega"} {
		if err := e.s.recordCloudStatus(name, cloudResultOK, oldSuccess); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.s.cloudUpload(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("restic check did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Both services were checked on before the job started; now switch both off
	// while the repository check runs, before either upload begins.
	for _, name := range []string{"google", "mega"} {
		if err := e.s.setCloudOff(name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitCloudIdle(t, e.s)

	cloudMu.Lock()
	result := cloudState.Result
	cloudMu.Unlock()
	if result != "nothing was uploaded: every service was switched off" {
		t.Fatalf("overall result %q", result)
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.DataDir, "cloud.last")); !os.IsNotExist(err) {
		t.Fatalf("cloud.last written when every service was off: %v", err)
	}
	services, err := e.s.cloudStatusFor([]string{"google", "mega"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"google", "mega"} {
		st := services[name]
		if st.Result != cloudResultSkipped || st.LastSuccess != oldSuccess.Format(time.RFC3339) || st.LastTry == "" || st.LastTry == st.LastSuccess {
			t.Fatalf("%s status after all-off run: %+v", name, st)
		}
	}
}

func TestCloudUploadResultNeverOkWhenNothingSent(t *testing.T) {
	cases := []struct {
		name    string
		repoErr error
		failed  []string
		sent    int
		skipped int
		want    string
	}{
		{"all off mid-run", nil, nil, 0, 2, "nothing was uploaded: every service was switched off"},
		{"nothing tried", nil, nil, 0, 0, "nothing was uploaded"},
		{"one sent one skipped", nil, nil, 1, 1, "ok"},
		{"one failed one sent", nil, []string{"mega"}, 1, 0, "upload failed: mega"},
		{"one failed none sent", nil, []string{"mega"}, 0, 0, "upload failed: mega"},
		{"repo error", errors.New("missing repo"), nil, 1, 0, "upload cancelled: missing repo"},
	}
	for _, c := range cases {
		got := cloudUploadResult(c.repoErr, c.failed, c.sent, c.skipped)
		if got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
		if c.sent == 0 && got == "ok" {
			t.Fatalf("%s: reported ok with nothing sent", c.name)
		}
	}
}

func TestCloudStatusRecordKeepsLastSuccessAndRejectsDamage(t *testing.T) {
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}}
	if services, err := s.cloudStatusFor([]string{"google"}); err != nil || services["google"] != (cloudServiceStatus{}) {
		t.Fatalf("missing history: %+v %v", services, err)
	}
	t0 := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	t1, t2, t3 := t0.Add(time.Hour), t0.Add(2*time.Hour), t0.Add(3*time.Hour)
	if err := s.recordCloudStatus("google", cloudResultOK, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.recordCloudStatus("google", cloudResultFailed, t1); err != nil {
		t.Fatal(err)
	}
	got := func() cloudServiceStatus {
		t.Helper()
		m, err := s.cloudStatusFor([]string{"google"})
		if err != nil {
			t.Fatal(err)
		}
		return m["google"]
	}
	if g := got(); g.LastSuccess != t0.Format(time.RFC3339) || g.LastTry != t1.Format(time.RFC3339) || g.Result != cloudResultFailed {
		t.Fatalf("after failure: %+v", g)
	}
	if err := s.recordCloudStatus("google", cloudResultSkipped, t2); err != nil {
		t.Fatal(err)
	}
	if g := got(); g.LastSuccess != t0.Format(time.RFC3339) || g.LastTry != t2.Format(time.RFC3339) || g.Result != cloudResultSkipped {
		t.Fatalf("after skip: %+v", g)
	}
	if err := s.recordCloudStatus("google", cloudResultOK, t3); err != nil {
		t.Fatal(err)
	}
	if g := got(); g.LastSuccess != t3.Format(time.RFC3339) || g.LastTry != t3.Format(time.RFC3339) || g.Result != cloudResultOK {
		t.Fatalf("after success: %+v", g)
	}
	if err := s.recordCloudStatus("nope", cloudResultOK, t3); err == nil {
		t.Fatal("unknown service accepted")
	}
	if err := s.recordCloudStatus("google", "done", t3); err == nil {
		t.Fatal("unknown result accepted")
	}
	// Only connected services are returned.
	if m, err := s.cloudStatusFor([]string{"mega"}); err != nil || m["mega"] != (cloudServiceStatus{}) || len(m) != 1 {
		t.Fatalf("connected filter: %+v %v", m, err)
	}
	// Only the three safe fields are stored.
	b, err := os.ReadFile(s.cloudStatusFile())
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	for k := range raw["google"] {
		if k != "lastSuccess" && k != "lastTry" && k != "result" {
			t.Fatalf("unexpected stored field %q", k)
		}
	}
	// A damaged file is reported, never silently treated as empty history.
	for _, bad := range []string{"", "[]", "null", "{broken"} {
		if err := os.WriteFile(s.cloudStatusFile(), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cloudStatusFor([]string{"google"}); err == nil {
			t.Fatalf("damaged history %q accepted", bad)
		}
	}
	if err := os.WriteFile(s.cloudStatusFile(), []byte(`{"other":{"result":"ok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if m, err := s.cloudStatusFor([]string{"google"}); err != nil || m["google"] != (cloudServiceStatus{}) {
		t.Fatalf("unknown service in history: %+v %v", m, err)
	}
}

func TestCloudStatusKeptAfterDisconnectAndReconnect(t *testing.T) {
	s := &Server{Cfg: &config.Config{DataDir: t.TempDir()}}
	at := time.Date(2025, 4, 5, 6, 7, 8, 0, time.UTC)
	if err := s.recordCloudStatus("google", cloudResultOK, at); err != nil {
		t.Fatal(err)
	}
	// Disconnected: no connected services are shown.
	if got, err := s.cloudStatusFor(nil); err != nil || len(got) != 0 {
		t.Fatalf("disconnected history: %+v %v", got, err)
	}
	// Reconnected with the same service name: its old history is still there.
	got, err := s.cloudStatusFor([]string{"google"})
	if err != nil {
		t.Fatal(err)
	}
	want := cloudServiceStatus{LastSuccess: at.Format(time.RFC3339), LastTry: at.Format(time.RFC3339), Result: cloudResultOK}
	if got["google"] != want {
		t.Fatalf("history after reconnect: %+v, want %+v", got["google"], want)
	}
}

func TestCloudGetReturnsServiceLines(t *testing.T) {
	e := setup(t)
	c, _ := e.login(t, "owner")
	if err := os.WriteFile(e.s.rcloneConf(), []byte("[google]\ntype = drive\ntoken = {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := e.do("GET", "/api/cloud", nil, c, "")
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var body struct {
		Connected []string                      `json:"connected"`
		Services  map[string]cloudServiceStatus `json:"services"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Connected) != 1 || body.Connected[0] != "google" {
		t.Fatalf("connected: %+v", body.Connected)
	}
	svc, ok := body.Services["google"]
	if !ok || svc != (cloudServiceStatus{}) {
		t.Fatalf("services: %+v", body.Services)
	}
	if _, ok := body.Services["mega"]; ok {
		t.Fatalf("unconnected service listed: %+v", body.Services)
	}
}
