package cmd

// Q8-13: the developer's signing key and the signature on a suggested release.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"emm/internal/models/userinput"
	"emm/internal/services"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

const keyEntry = "devkey:" + testAdminEmail

// The same literal is in the module server's test, so the two message builders cannot drift.
func TestDeveloperMessage(t *testing.T) {
	got := string(services.DeveloperMessage("sampler", "1.2.0", "ABCD"))
	if want := "eva-module-dev-v1\nsampler\n1.2.0\nabcd"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// publicOfStored is the public half of the seed in the keyring.
func publicOfStored(t *testing.T) (string, string) {
	t.Helper()
	stored, err := keyring.Get(testServiceName, keyEntry)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := base64.StdEncoding.DecodeString(stored)
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatal("the stored key is no ed25519 seed")
	}
	return base64.StdEncoding.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)), stored
}

func TestKeyCreateRegistersThePublicHalfAndNeverOverwrites(t *testing.T) {
	sent := []string{}
	status := http.StatusOK
	a, printer := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/auth/developer-key" || r.Header.Get("Authorization") != "Bearer access-token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		sent = append(sent, decodeBody(t, r)["publicKey"])
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"result":false,"error":"developer_key_exists"}`))
	}))
	if _, err := a.DeveloperPublicKey(); err == nil {
		t.Error("show without a key did not fail")
	}
	if err := a.CreateDeveloperKey("access-token"); err != nil {
		t.Fatal(err)
	}
	public, seed := publicOfStored(t)
	status = http.StatusConflict
	err := a.CreateDeveloperKey("access-token")
	if err == nil || !strings.Contains(err.Error(), "developer_key_exists") {
		t.Errorf("second create: %v, want developer_key_exists", err)
	}
	if _, again := publicOfStored(t); again != seed {
		t.Error("the stored key was overwritten")
	}
	if len(sent) != 2 || sent[0] != public || sent[1] != public {
		t.Error("the server did not get the public half of the stored key both times")
	}
	if shown, err := a.DeveloperPublicKey(); err != nil || shown != public {
		t.Errorf("show: %v", err)
	}
	if strings.Contains(printer.all()+err.Error(), seed) {
		t.Error("the private key is in the output")
	}
}

// suggestServer lists one module and records the suggest.
func suggestServer(signature *string, calls *int, refusal string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.URL.Path == "/api/modules/user" {
			_, _ = w.Write([]byte(`{"result":true,"value":[{"id":3,"repoName":"sampler"}]}`))
			return
		}
		*signature = r.FormValue("developerSignature")
		if refusal != "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"result":false,"error":"` + refusal + `"}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":true,"value":1}`))
	}
}

func suggestParams(moduleFile string) *userinput.ModuleReleaseSuggestionParams {
	return &userinput.ModuleReleaseSuggestionParams{ModuleRepr: "sampler", Version: "1.2.0", ModuleFile: moduleFile}
}

func TestSuggestSignsTheLocalFile(t *testing.T) {
	signature, calls := "", 0
	a, _ := signedInApp(t, suggestServer(&signature, &calls, ""))
	file := filepath.Join(t.TempDir(), "module.tar.gz")
	if err := os.WriteFile(file, []byte("the module package"), 0o644); err != nil {
		t.Fatal(err)
	}

	// no key: nothing to sign, and a named file is refused before anything is sent
	if err := a.SuggestModuleRelease("access-token", suggestParams(file)); err == nil || calls != 0 {
		t.Errorf("--module-file without a key: %v, %d calls", err, calls)
	}
	if err := a.SuggestModuleRelease("access-token", suggestParams("")); err != nil || signature != "" || calls != 2 {
		t.Fatalf("unsigned suggest without a key: %v, %d calls", err, calls)
	}

	seed := make([]byte, ed25519.SeedSize)
	seed[0] = 1
	if err := keyring.Set(testServiceName, keyEntry, base64.StdEncoding.EncodeToString(seed)); err != nil {
		t.Fatal(err)
	}
	calls = 0
	if err := a.SuggestModuleRelease("access-token", suggestParams("")); err == nil || !strings.Contains(err.Error(), "--module-file") || calls != 0 {
		t.Errorf("a key and no --module-file: %v, %d calls", err, calls)
	}
	if err := a.SuggestModuleRelease("access-token", suggestParams(file+".missing")); err == nil || calls != 0 {
		t.Errorf("a missing file: %v, %d calls", err, calls)
	}
	if err := a.SuggestModuleRelease("access-token", suggestParams(file)); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("the module package"))
	sig, err := base64.StdEncoding.DecodeString(signature)
	public := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	if err != nil || !ed25519.Verify(public, services.DeveloperMessage("sampler", "1.2.0", hex.EncodeToString(sum[:])), sig) {
		t.Error("the sent signature does not verify over the local file")
	}
}

func TestSuggestRefusalShowsTheServersCode(t *testing.T) {
	signature, calls := "", 0
	a, printer := signedInApp(t, suggestServer(&signature, &calls, "developer_signature_required"))
	if err := a.SuggestModuleRelease("access-token", suggestParams("")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(printer.all(), "developer_signature_required") {
		t.Errorf("output %q does not name the code", printer.all())
	}
}
