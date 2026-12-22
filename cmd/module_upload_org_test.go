package cmd

import (
	"emm/internal/models/userinput"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const noOrgMessage = "this developer account is not linked to an organization: ask an organization admin to link it before publishing for the organization"

// uploadStub answers /api/modules/upload and records the multipart form it got
func uploadStub(t *testing.T, form *map[string][]string, status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/modules/upload" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("not multipart: %v", err)
		}
		*form = r.MultipartForm.Value
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

func uploadFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "main.eva")
	if err := os.WriteFile(p, []byte("module"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUploadSendsForOrgOnlyWithTheOrgFlag(t *testing.T) {
	for _, forOrg := range []bool{false, true} {
		var form map[string][]string
		a, _ := signedInApp(t, uploadStub(t, &form, http.StatusOK, `{"result":true}`))
		params := &userinput.UploadParams{Title: "Sampler", Repr: "sampler", ForOrg: forOrg}
		if err := a.UploadModule("access-token", []string{uploadFile(t)}, params); err != nil {
			t.Fatalf("upload (org=%v): %v", forOrg, err)
		}
		v, sent := form["forOrg"]
		if forOrg && (!sent || len(v) != 1 || v[0] != "1") {
			t.Errorf("with --org want forOrg=1, got %v", v)
		}
		if !forOrg && sent {
			t.Errorf("without --org the field must not be sent, got %v", v)
		}
	}
}

func TestUploadForOrgWithoutALinkShowsTheServersMessage(t *testing.T) {
	var form map[string][]string
	a, _ := signedInApp(t, uploadStub(t, &form, http.StatusBadRequest, `{"result":false,"error":"`+noOrgMessage+`"}`))
	params := &userinput.UploadParams{Title: "Sampler", Repr: "sampler", ForOrg: true}
	err := a.UploadModule("access-token", []string{uploadFile(t)}, params)
	if err == nil || !strings.Contains(err.Error(), "not linked to an organization") || !strings.Contains(err.Error(), "ask an organization admin") {
		t.Fatalf("want the server's clear message, got %v", err)
	}
}

func TestUploadCommandHasTheOrgFlag(t *testing.T) {
	f := NewModuleUploadCommand(createMockApp()).Flags().Lookup("org")
	if f == nil || f.DefValue != "false" || !strings.Contains(f.Usage, "organization") {
		t.Fatalf("want a boolean --org flag with help, got %v", f)
	}
}
