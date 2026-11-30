package cascade

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
)

func TestSudoPasswordCanBeSetAndClearedWithoutReplacingSSHKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pemKey, err := ssh.MarshalPrivateKey(privateKey, "")
	if err != nil {
		t.Fatal(err)
	}
	key := string(pem.EncodeToMemory(pemKey))
	service := &SshAccessService{}
	input := SshAccessInput{Name: "node", Host: "node.example", Username: "admin", AuthType: AuthKey, Secret: key}
	row, err := service.Create(&input)
	if err != nil {
		t.Fatal(err)
	}

	input.Secret = ""
	const password = " a'\"$ password "
	input.SudoPassword = password
	row, err = service.Update(row.Id, &input)
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if row.SudoPassword == "" || row.SudoPassword == password || strings.Contains(string(public), row.SudoPassword) {
		t.Fatal("sudo password must be encrypted at rest and omitted from responses")
	}

	input.SudoPassword = ""
	if _, err := service.Update(row.Id, &input); err != nil {
		t.Fatal(err)
	}
	target, err := service.Target(row.Id, "")
	if err != nil {
		t.Fatal(err)
	}
	if target.Secret != key || target.SudoPassword != password || target.AuthType != AuthKey {
		t.Fatal("editing must preserve the sudo password and private key")
	}

	input.ClearSudoPassword = true
	if _, err := service.Update(row.Id, &input); err != nil {
		t.Fatal(err)
	}
	target, err = service.Target(row.Id, "")
	if err != nil {
		t.Fatal(err)
	}
	if target.SudoPassword != "" || target.Secret != key {
		t.Fatal("clearing sudo password must preserve the SSH key")
	}
}
