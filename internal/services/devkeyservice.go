package services

// Developer signing keys (Q8-13): the private seed of an ed25519 key stays in the OS keyring under its own
// entry, the module server gets the public half, and a suggested release is signed over module.tar.gz.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"emm/internal/models"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	DeveloperKeyEndpoint = "/developer-key"
	// devKeyPrefix + email is the keyring entry of the private seed; logout does not touch it
	devKeyPrefix = "devkey:"
)

// DeveloperMessage is what a developer signature covers: name is the module's repoName, sha the hex sha256
// of module.tar.gz. The module server builds the same bytes.
func DeveloperMessage(name, version, sha string) []byte {
	return []byte(strings.Join([]string{"eva-module-dev-v1", name, version, strings.ToLower(sha)}, "\n"))
}

// developerKey is the signed-in user's signing key, nil when this machine has none.
func (inst AuthService) developerKey() (ed25519.PrivateKey, error) {
	email, err := inst.GetActiveUser()
	if err != nil {
		return nil, err
	}
	stored, err := inst.keyringService.LoadToken(devKeyPrefix + email)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't read the signing key from the keyring: %w", err)
	}
	seed, err := base64.StdEncoding.DecodeString(stored)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("the signing key in the keyring is not readable")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func publicText(key ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}

// DeveloperPublicKey is the public half of the stored signing key.
func (inst AuthService) DeveloperPublicKey() (string, error) {
	key, err := inst.developerKey()
	if err != nil {
		return "", err
	}
	if key == nil {
		return "", fmt.Errorf("there is no signing key on this machine: run `emm key create`")
	}
	return publicText(key), nil
}

// CreateDeveloperKey registers the signing key's public half. A stored key is never overwritten: it is
// sent again (a registration that failed before).
func (inst *AuthService) CreateDeveloperKey(token string) error {
	key, err := inst.developerKey()
	if err != nil {
		return err
	}
	if key == nil {
		email, err := inst.GetActiveUser()
		if err != nil {
			return err
		}
		_, key, err = ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		// stored first: a registered key whose private half is lost needs an administrator
		if err := inst.keyringService.SaveToken(devKeyPrefix+email, base64.StdEncoding.EncodeToString(key.Seed())); err != nil {
			return fmt.Errorf("couldn't store the signing key in the keyring: %w", err)
		}
	}
	public := publicText(key)
	cb := func(theToken string) (*http.Response, error) {
		url, err := inst.backend.GetServerURL()
		if err != nil {
			return nil, err
		}
		payload, _ := json.Marshal(map[string]string{"publicKey": public})
		req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s%s%s%s", url, APIGroup, AuthGroup, DeveloperKeyEndpoint), bytes.NewBuffer(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+theToken)
		return http.DefaultClient.Do(req)
	}
	resp, err := inst.PerformSafeCall(token, cb)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var response models.ErrorResult
		b, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(b, &response); err != nil {
			return fmt.Errorf("the key was not registered (status %d)", resp.StatusCode)
		}
		hint := ""
		if response.Error == "developer_key_exists" {
			hint = ": if the registered key is not the one `emm key show` prints, ask a platform admin to replace it"
		}
		return fmt.Errorf("the key was not registered: %s%s", refusalText(response), hint)
	}
	inst.output.Info("The signing key is registered. Its public half: " + public)
	return nil
}

// refusalText is the server's refusal: its code or message, and the details when it sends them.
func refusalText(r models.ErrorResult) string {
	if r.Details == "" || r.Details == r.Error {
		return r.Error
	}
	if r.Error == "" {
		return r.Details
	}
	return r.Error + ": " + r.Details
}

func fileSha256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// releaseSigner checks the key and the file before anything is sent. It answers nil when there is nothing to
// sign with and no file was named; otherwise it signs a release of the named module.
func (inst AuthService) releaseSigner(moduleFile string) (func(name, version string) string, error) {
	key, err := inst.developerKey()
	if err != nil {
		return nil, err
	}
	switch {
	case key == nil && moduleFile == "":
		return nil, nil
	case key == nil:
		return nil, fmt.Errorf("--module-file needs a signing key: run `emm key create`")
	case moduleFile == "":
		return nil, fmt.Errorf("you have a signing key: name the module.tar.gz you uploaded with --module-file")
	}
	sha, err := fileSha256(moduleFile)
	if err != nil {
		return nil, fmt.Errorf("couldn't read --module-file: %w", err)
	}
	return func(name, version string) string {
		return base64.StdEncoding.EncodeToString(ed25519.Sign(key, DeveloperMessage(name, version, sha)))
	}, nil
}
