package cmd

import (
	"context"
	"emm/internal/app"
	"emm/internal/config"
	"emm/internal/output"
	"emm/internal/services"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/zalando/go-keyring"
)

const (
	testAdminEmail  = "admin@example.org"
	testCurrentPwd  = "Cur-rent-pass-123"
	testNewPwd      = "Brand-new-pass-456"
	testTempPwd     = "Temp-pass-789-xyz"
	testServiceName = "emm"
)

// recordingPrinter keeps what EMM would show, so tests can check no password is in it
type recordingPrinter struct {
	output.Printer
	lines []string
	flag  bool
}

func (p *recordingPrinter) Info(msg string)  { p.lines = append(p.lines, msg) }
func (p *recordingPrinter) Error(err error)  { p.lines = append(p.lines, err.Error()) }
func (p *recordingPrinter) Warn(msg string)  { p.lines = append(p.lines, msg) }
func (p *recordingPrinter) Success(m string) { p.lines = append(p.lines, m) }
func (p *recordingPrinter) VerboseInfo(msg string) {
	p.lines = append(p.lines, msg)
}
func (p *recordingPrinter) GetVerboseFlagPointer() *bool { return &p.flag }
func (p *recordingPrinter) all() string                  { return strings.Join(p.lines, "\n") }

// liveServer serves handler on 127.0.0.1 in the throwaway range 33380-33399
func liveServer(t *testing.T, handler http.Handler) (host string, port string) {
	t.Helper()
	for p := 33380; p <= 33399; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			continue
		}
		srv := httptest.NewUnstartedServer(handler)
		srv.Listener.Close()
		srv.Listener = l
		srv.Start()
		t.Cleanup(srv.Close)
		return "127.0.0.1", fmt.Sprint(p)
	}
	t.Fatal("no free port in 33380-33399")
	return "", ""
}

// signedInApp is a real EMMApp pointed at handler, with an in-memory keyring and testAdminEmail signed in
func signedInApp(t *testing.T, handler http.Handler) (*app.EMMApp, *recordingPrinter) {
	t.Helper()
	keyring.MockInit()
	host, port := liveServer(t, handler)
	config.TheConfigReader = nil
	config.InitWithPropertiesMap(&map[string]string{
		"protocol": "http", "server": host, "port": port, "app_name": testServiceName, "currentUserKey": "EMMCurrentUser", "maxUploadSize": "8388608",
	})
	t.Cleanup(func() { config.TheConfigReader = nil })

	cwd := t.TempDir()
	auth := services.NewAuthService()
	moduleService := services.NewModuleService(auth)
	releaseService := services.NewModuleReleaseService(auth)
	bookkeeping := &services.ProjectBookkeepingService{}
	supervise := services.NewSupervisionService(auth)
	printer := &recordingPrinter{}
	a := app.NewEMMApp(cwd, services.NewModuleSearchService(), auth, moduleService, releaseService, bookkeeping,
		services.NewInstallService(cwd, bookkeeping, releaseService), supervise, printer)
	if err := a.Init(); err != nil {
		t.Fatal(err)
	}
	props := config.TheConfigReader.GetProperties()
	auth.SetProperties(props)
	moduleService.SetProperties(props)
	supervise.SetProperties(props)
	_ = keyring.Set(testServiceName, "EMMCurrentUser", testAdminEmail)
	_ = keyring.Set(testServiceName, testAdminEmail, "access-token refresh-token")
	return a, printer
}

// typing makes readPassword answer from answers, in order, and records the prompts
func typing(t *testing.T, answers ...string) *[]string {
	t.Helper()
	prompts := []string{}
	old := readPassword
	t.Cleanup(func() { readPassword = old })
	readPassword = func(prompt string) (string, error) {
		prompts = append(prompts, prompt)
		if len(answers) == 0 {
			t.Fatalf("asked for more passwords than the test typed: %q", prompt)
		}
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}
	return &prompts
}

func decodeBody(t *testing.T, r *http.Request) map[string]string {
	t.Helper()
	var m map[string]string
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		t.Errorf("body is not JSON: %v", err)
	}
	return m
}

func TestChangePasswordSendsBothPasswordsWithTheLoginToken(t *testing.T) {
	var got map[string]string
	a, printer := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/auth/change-password" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Errorf("not sent with the login token")
		}
		got = decodeBody(t, r)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result":true,"message":"Password was changed"}`))
	}))
	prompts := typing(t, testCurrentPwd, testNewPwd, testNewPwd)

	if err := changePassword(a); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if got["currentPassword"] != testCurrentPwd || got["newPassword"] != testNewPwd || len(got) != 2 {
		t.Errorf("wrong payload keys: %v", mapKeys(got))
	}
	if len(*prompts) != 3 {
		t.Errorf("want 3 prompts (current, new, new again), got %v", *prompts)
	}
	assertNoPasswords(t, printer.all(), strings.Join(*prompts, "\n"))
}

func TestChangePasswordRefusesDifferentRepeatsWithoutAsking(t *testing.T) {
	a, _ := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no request expected, got %s", r.URL.Path)
	}))
	typing(t, testCurrentPwd, testNewPwd, testNewPwd+"x")
	if err := changePassword(a); err == nil || !strings.Contains(err.Error(), "differ") {
		t.Fatalf("want the repeats-differ error, got %v", err)
	}
}

func TestChangePasswordServerRefusalIsReportedWithoutPasswords(t *testing.T) {
	a, _ := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"result":false,"error":"Couldn't change the password"}`))
	}))
	typing(t, testCurrentPwd, testNewPwd, testNewPwd)
	err := changePassword(a)
	if err == nil || !strings.Contains(err.Error(), "Couldn't change the password") {
		t.Fatalf("want the server's refusal, got %v", err)
	}
	assertNoPasswords(t, err.Error())
}

func TestEveryCommandNamesChangePasswordWhenTheServerRequiresIt(t *testing.T) {
	a, printer := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"result":false,"error":"password change required"}`))
	}))
	if err := a.GetUserModules("access-token"); err != nil {
		printer.Error(err)
	}
	if !strings.Contains(printer.all(), "emm change-password") {
		t.Errorf("want the message to name `emm change-password`, got %q", printer.all())
	}

	typing(t, testTempPwd)
	err := createDeveloper(userCreateCmdForTest(), a, "dev@example.org", "dev", "Dee", "Veloper")
	if err == nil || !strings.Contains(err.Error(), "emm change-password") {
		t.Errorf("want `emm change-password` in %v", err)
	}
}

func TestOtherForbiddenAnswersAreNotMistakenForTheTemporaryPassword(t *testing.T) {
	a, printer := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"Forbidden"}`))
	}))
	if err := a.GetUserModules("access-token"); err != nil {
		printer.Error(err)
	}
	if strings.Contains(printer.all(), "change-password") {
		t.Errorf("a plain 403 must not mention change-password: %q", printer.all())
	}
}

func TestUserCreateSendsTheDeveloperAndTheTemporaryPassword(t *testing.T) {
	var got map[string]string
	a, printer := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/supervise/create/developer" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Errorf("not sent with the administrator's token")
		}
		got = decodeBody(t, r)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":true}`))
	}))
	prompts := typing(t, testTempPwd)

	if err := createDeveloper(userCreateCmdForTest(), a, "dev@example.org", "dev", "Dee", "Veloper"); err != nil {
		t.Fatalf("create: %v", err)
	}
	want := map[string]string{"email": "dev@example.org", "handle": "dev", "firstName": "Dee", "lastName": "Veloper", "temporaryPassword": testTempPwd}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("field %s not sent as expected", k)
		}
	}
	if len(*prompts) != 1 {
		t.Errorf("want one prompt, got %v", *prompts)
	}
	assertNoPasswords(t, printer.all(), strings.Join(*prompts, "\n"))
}

func TestUserCreateConflictIsAClearMessage(t *testing.T) {
	a, printer := signedInApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"result":false,"error":"Couldn't create the developer, email already in use"}`))
	}))
	typing(t, testTempPwd)
	err := createDeveloper(userCreateCmdForTest(), a, "dev@example.org", "dev", "Dee", "Veloper")
	if err == nil || !strings.Contains(err.Error(), "not created") || !strings.Contains(err.Error(), "taken") {
		t.Fatalf("want a clear conflict message, got %v", err)
	}
	assertNoPasswords(t, err.Error(), printer.all())
}

func TestPasswordsAreNeverFlags(t *testing.T) {
	a := createMockApp()
	for name, flags := range map[string]*pflag.FlagSet{
		"change-password": NewChangePasswordCommand(a).Flags(),
		"user create":     NewUserCreateCommand(a).Flags(),
	} {
		flags.VisitAll(func(f *pflag.Flag) {
			if strings.Contains(strings.ToLower(f.Name), "pass") {
				t.Errorf("%s has a password flag --%s", name, f.Name)
			}
		})
	}
}

func userCreateCmdForTest() *cobra.Command {
	c := &cobra.Command{}
	c.SetContext(context.Background())
	return c
}

func TestUserCreateRequiresAllFourFlags(t *testing.T) {
	cmd := NewUserCreateCommand(createMockApp())
	for _, name := range []string{"email", "handle", "firstname", "lastname"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("missing --%s", name)
		}
	}
	if _, err := executeCommand(t, cmd, "--email", "dev@example.org"); err == nil {
		t.Error("want an error when handle, firstname and lastname are missing")
	}
}

func mapKeys(m map[string]string) []string {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func assertNoPasswords(t *testing.T, texts ...string) {
	t.Helper()
	for _, text := range texts {
		for _, pwd := range []string{testCurrentPwd, testNewPwd, testTempPwd} {
			if strings.Contains(text, pwd) {
				t.Errorf("a password appears in the output: %q", text)
			}
		}
	}
}
