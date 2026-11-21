package update

import (
	"crypto/ed25519"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sshKeygen makes an ed25519 key with ssh-keygen (skips without it).
func sshKeygen(t *testing.T) (dir, keyFile string, pub ed25519.PublicKey) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not available")
	}
	dir = t.TempDir()
	keyFile = filepath.Join(dir, "release")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", keyFile).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	b, _ := os.ReadFile(keyFile + ".pub")
	pub, err := ParsePublicKey(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return dir, keyFile, pub
}

func sshSign(t *testing.T, keyFile, namespace string, msg []byte) []byte {
	t.Helper()
	f := filepath.Join(t.TempDir(), "SHA256SUMS")
	os.WriteFile(f, msg, 0o644)
	if out, err := exec.Command("ssh-keygen", "-q", "-Y", "sign", "-n", namespace, "-f", keyFile, f).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen -Y sign: %v %s", err, out)
	}
	sig, _ := os.ReadFile(f + ".sig")
	return sig
}

// Signatures made by ssh-keygen (as make dist does) verify; ones for another
// namespace, by another key, or over other data do not.
func TestVerifiesSSHKeygenSignatures(t *testing.T) {
	_, keyFile, pub := sshKeygen(t)
	msg := []byte("abc  aoc_linux_amd64.tar.gz\n")
	sig := sshSign(t, keyFile, Namespace, msg)
	id, err := Verify([]ed25519.PublicKey{pub}, msg, sig)
	if err != nil || id != KeyID(pub) || !strings.HasPrefix(id, "SHA256:") {
		t.Fatalf("verify: %q %v", id, err)
	}
	// The fingerprint is the one ssh-keygen shows.
	out, _ := exec.Command("ssh-keygen", "-l", "-f", keyFile+".pub").Output()
	if !strings.Contains(string(out), id) {
		t.Fatalf("fingerprint %s not in %q", id, out)
	}
	if _, err := Verify([]ed25519.PublicKey{pub}, append(msg, 'x'), sig); err == nil {
		t.Fatal("verified other data")
	}
	if _, err := Verify([]ed25519.PublicKey{pub}, msg, sshSign(t, keyFile, "git", msg)); err == nil || !strings.Contains(err.Error(), `signed for "git"`) {
		t.Fatalf("git-namespace signature: %v", err)
	}
	other, _, _ := GenerateKey("other")
	if _, err := Verify([]ed25519.PublicKey{other.Public().(ed25519.PublicKey)}, msg, sig); err == nil || !strings.Contains(err.Error(), "does not trust") {
		t.Fatalf("untrusted key: %v", err)
	}
	if _, err := Verify(nil, msg, sig); err == nil || !strings.Contains(err.Error(), "embeds no release keys") {
		t.Fatalf("no keys: %v", err)
	}
}

// Our own signer (tests, rehearsals) produces what ssh-keygen accepts.
func TestSignIsWhatSSHKeygenVerifies(t *testing.T) {
	dir, _, _ := sshKeygen(t)
	priv, line, _ := GenerateKey("go")
	msg := []byte("def  install.sh\n")
	sigFile, msgFile, signers := filepath.Join(dir, "m.sig"), filepath.Join(dir, "m"), filepath.Join(dir, "allowed")
	os.WriteFile(sigFile, Sign(priv, msg), 0o644)
	os.WriteFile(msgFile, msg, 0o644)
	os.WriteFile(signers, []byte("release@aoc "+line+"\n"), 0o644)
	in, _ := os.Open(msgFile)
	defer in.Close()
	cmd := exec.Command("ssh-keygen", "-Y", "verify", "-f", signers, "-I", "release@aoc", "-n", Namespace, "-s", sigFile)
	cmd.Stdin = in
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen rejected our signature: %v %s", err, out)
	}
}

func TestParsePublicKeys(t *testing.T) {
	_, line, _ := GenerateKey("a b")
	keys, err := ParsePublicKeys([]byte("# comment\n\n" + line + "\n"))
	if err != nil || len(keys) != 1 {
		t.Fatalf("%v %v", keys, err)
	}
	for _, bad := range []string{"ed25519 AAAA", "ssh-rsa AAAAB3NzaC1yc2E x", "ssh-ed25519 !!!", "ssh-ed25519 " + strings.Fields(line)[1][:20]} {
		if _, err := ParsePublicKeys([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := ParsePublicKeys(releasePub); err != nil {
		t.Fatalf("release.pub: %v", err)
	}
}
