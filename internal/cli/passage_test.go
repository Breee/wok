package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/wok/internal/config"
)

func TestPoliciesPlanApplyAndRefuseReplacement(t *testing.T) {
	if _, err := exec.LookPath("age"); err != nil {
		t.Skip("age not installed")
	}
	if _, err := exec.LookPath("age-keygen"); err != nil {
		t.Skip("age-keygen not installed")
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "identity")
	if err := exec.Command("age-keygen", "-o", key).Run(); err != nil {
		t.Fatal(err)
	}
	public, err := exec.Command("age-keygen", "-y", key).Output()
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(dir, "store")
	policy := &config.Passage{Recipients: map[string][]string{
		"reader": {strings.TrimSpace(string(public))},
	}}
	var output bytes.Buffer
	if err := reconcilePolicies(store, policy, false, &output); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store, "reader", ".age-recipients")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("plan must not write policy files")
	}
	if err := reconcilePolicies(store, policy, true, &output); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("policy permissions: %v, %v", info, err)
	}
	encrypt := exec.Command("age", "-R", path)
	encrypt.Stdin = strings.NewReader("disposable test password")
	ciphertext, err := encrypt.Output()
	if err != nil {
		t.Fatal(err)
	}
	decrypt := exec.Command("age", "-d", "-i", key)
	decrypt.Stdin = bytes.NewReader(ciphertext)
	plaintext, err := decrypt.Output()
	if err != nil || string(plaintext) != "disposable test password" {
		t.Fatalf("policy encryption roundtrip failed: %v", err)
	}
	if err := reconcilePolicies(store, policy, true, &output); err != nil {
		t.Fatalf("reapply: %v", err)
	}

	policy.Recipients["reader"] = []string{"age1pq1different"}
	if err := reconcilePolicies(store, policy, true, &output); err == nil || !strings.Contains(err.Error(), "migration required") {
		t.Fatalf("replacement should require migration: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(public) {
		t.Fatal("existing policy changed")
	}
}

func TestInvalidRecipientsLeaveStoreUntouched(t *testing.T) {
	if _, err := exec.LookPath("age"); err != nil {
		t.Skip("age not installed")
	}
	store := filepath.Join(t.TempDir(), "store")
	policy := &config.Passage{Recipients: map[string][]string{"admin": {"not-an-age-recipient"}}}
	if err := reconcilePolicies(store, policy, true, &bytes.Buffer{}); err == nil {
		t.Fatal("age must reject the invalid recipient")
	}
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatal("invalid recipients must not create store directories")
	}
}

func TestPoliciesRejectUnsafeCollections(t *testing.T) {
	for _, scenario := range []string{"escape", "symlink", "existing entries", "symlink policy"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			store := filepath.Join(dir, "store")
			if err := os.MkdirAll(filepath.Join(store, "collection"), 0700); err != nil {
				t.Fatal(err)
			}
			collection := "collection"
			switch scenario {
			case "escape":
				collection = "../outside"
			case "symlink":
				collection = "linked"
				if err := os.Symlink(dir, filepath.Join(store, collection)); err != nil {
					t.Fatal(err)
				}
			case "existing entries":
				if err := os.WriteFile(filepath.Join(store, collection, "secret.age"), []byte("ciphertext"), 0600); err != nil {
					t.Fatal(err)
				}
				collection = "."
			case "symlink policy":
				if err := os.Symlink(filepath.Join(dir, "outside"), filepath.Join(store, collection, ".age-recipients")); err != nil {
					t.Fatal(err)
				}
			}
			policy := &config.Passage{Recipients: map[string][]string{collection: {"recipient"}}}
			if err := reconcilePolicies(store, policy, false, &bytes.Buffer{}); err == nil {
				t.Fatal("expected unsafe policy error")
			}
		})
	}
}

func TestCreatePolicyDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".age-recipients")
	if err := createPolicy(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := createPolicy(path, []byte("second")); err == nil {
		t.Fatal("expected existing policy error")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "first" {
		t.Fatal("existing policy was overwritten")
	}
}

func requirePQAge(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("age"); err != nil {
		t.Skip("age not installed")
	}
	if !agePQCPolicySupported("YES") {
		t.Skip("installed age does not support PQ enforcement")
	}
}

func TestPassageEnvDoesNotInheritRecipientOverrides(t *testing.T) {
	requirePQAge(t)
	t.Setenv("PASSAGE_AGE", "/unexpected-age")
	t.Setenv("PASSAGE_RECIPIENTS", "unexpected")
	t.Setenv("PASSAGE_RECIPIENTS_FILE", "/unexpected")
	t.Setenv("PASSAGE_DIR", "/unexpected")
	t.Setenv("PASSAGE_IDENTITIES_FILE", "/unexpected")
	entries, err := passageEnv("/mounted")
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(entries, "\n")
	if strings.Contains(env, "PASSAGE_RECIPIENTS") || strings.Contains(env, "/unexpected") {
		t.Fatal("inherited recipient or store override")
	}
	if !strings.Contains(env, "PASSAGE_DIR=/mounted/store") || !strings.Contains(env, "PASSAGE_IDENTITIES_FILE=/mounted/identities") {
		t.Fatal("missing vault-scoped Passage paths")
	}
	if !strings.Contains(env, "PASSAGE_AGE=age") {
		t.Fatal("Passage encryption backend must use the installed age")
	}
}

func TestPassagePrefersConnectedYubiKey(t *testing.T) {
	requirePQAge(t)
	dir := t.TempDir()
	bin := t.TempDir()
	identities := "# software\nAGE-SECRET-KEY-PQ-1TEST\n# first\nAGE-PLUGIN-YUBIKEY-1FIRST\n# second\nAGE-PLUGIN-YUBIKEY-1SECOND\n"
	if err := os.WriteFile(filepath.Join(dir, "identities"), []byte(identities), 0600); err != nil {
		t.Fatal(err)
	}
	plugin := "#!/bin/sh\nif [ \"$YUBI_FAIL\" = yes ]; then echo 'device unavailable' >&2; exit 1; fi\nprintf '%s\\n' \"$CONNECTED_IDENTITY\"\n"
	passage := "#!/bin/sh\ncat \"$PASSAGE_IDENTITIES_FILE\"\n"
	for name, script := range map[string]string{"age-plugin-yubikey": plugin, "passage": passage} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CONNECTED_IDENTITY", "AGE-PLUGIN-YUBIKEY-1SECOND")
	var output bytes.Buffer
	if err := passageRunPQC(context.Background(), dir, []string{"show", "test"}, nil, &output, io.Discard, "ALLOW_ONLY_DECRYPT"); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	if !strings.Contains(got, "AGE-SECRET-KEY-PQ-1TEST") ||
		!strings.Contains(got, "AGE-PLUGIN-YUBIKEY-1FIRST") ||
		!strings.Contains(got, "AGE-PLUGIN-YUBIKEY-1SECOND") ||
		strings.Index(got, "AGE-PLUGIN-YUBIKEY-1SECOND") > strings.Index(got, "AGE-PLUGIN-YUBIKEY-1FIRST") {
		t.Fatal("connected YubiKey must be tried first without losing other identities")
	}
	original, err := os.ReadFile(filepath.Join(dir, "identities"))
	if err != nil || string(original) != identities {
		t.Fatal("persistent identity file must not be changed")
	}
	temporary, err := filepath.Glob(filepath.Join(dir, ".passage-identities-*"))
	if err != nil || len(temporary) != 0 {
		t.Fatal("temporary identity file must be removed")
	}

	t.Setenv("CONNECTED_IDENTITY", "")
	path, err := passageIdentities(context.Background(), dir, []string{"show", "test"}, io.Discard)
	if err != nil || path != "" {
		t.Fatalf("no connected key must preserve original prompting: %q, %v", path, err)
	}
	t.Setenv("YUBI_FAIL", "yes")
	var warnings bytes.Buffer
	path, err = passageIdentities(context.Background(), dir, []string{"show", "test"}, &warnings)
	if err != nil || path != "" || !strings.Contains(warnings.String(), "cannot detect connected YubiKeys") {
		t.Fatalf("discovery failure must warn and preserve original prompting: %q, %v", path, err)
	}
}

func TestPQEnvironmentModesAndRecipientClassification(t *testing.T) {
	requirePQAge(t)
	t.Setenv("AGE_PQC_REQUIRED", "ALLOW_INSECURE")
	t.Setenv("AGE_PQC_WARNINGS", "OFF")
	env, err := ageEnvironmentPQC("")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "AGE_PQC_WARNINGS") {
		t.Fatal("age PQ warnings must not be suppressed")
	}
	if !strings.Contains(joined, "AGE_PQC_REQUIRED=YES") {
		t.Fatal("new encryption must require PQ")
	}
	env, err = ageEnvironmentPQC("ALLOW_ONLY_DECRYPT")
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(env, "\n")
	if !strings.Contains(joined, "AGE_PQC_REQUIRED=ALLOW_ONLY_DECRYPT") {
		t.Fatal("migration mode must be explicit")
	}

	if got := RecipientKind("age1pq1native"); got != "native-software-pq" {
		t.Fatalf("native classification: %s", got)
	}
	if got := RecipientKind("age1tagpq1candidate"); got != "hybrid-yubikey-pq-candidate" {
		t.Fatalf("hybrid classification: %s", got)
	}
	if got := RecipientKind("age1yubikey1legacy"); got != "legacy-yubikey" {
		t.Fatalf("legacy hardware classification: %s", got)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "identities")
	if err := os.WriteFile(path, []byte("# verified YubiKey recipient: age1tagpq1candidate\nAGE-PLUGIN-YUBIKEY-1TEST\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if protection, err := VerifiedRecipientProtection([]string{"age1tagpq1candidate"}, path); err != nil || protection != "yubikey" {
		t.Fatalf("verified hybrid association: protection=%q err=%v", protection, err)
	}
	if _, err := VerifiedRecipientProtection([]string{"age1tagpq1other"}, path); err == nil {
		t.Fatal("tag prefix alone must not prove a YubiKey association")
	}
	if _, err := VerifiedRecipientProtection([]string{"age1yubikey1legacy"}, path); err == nil {
		t.Fatal("legacy YubiKey encryption must be rejected")
	}
}

func TestAgeEnvironmentRejectsUnsupportedPQEnforcement(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "age"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGE_PQC_REQUIRED", "ALLOW_INSECURE")
	for _, mode := range []string{"", "ALLOW_ONLY_DECRYPT", "ALLOW_INSECURE"} {
		if _, err := ageEnvironmentPQC(mode); err == nil {
			t.Fatalf("mode %q must be rejected", mode)
		}
	}
}

func TestAgeEnvironmentEnforcesPQForWrites(t *testing.T) {
	requirePQAge(t)
	t.Setenv("AGE_PQC_REQUIRED", "ALLOW_INSECURE")
	t.Setenv("AGE_PQC_WARNINGS", "OFF")
	const classicRecipient = "age1lvyvwawkr0mcnnnncaghunadrqkmuf9e6507x9y920xxpp866cnql7dp2z"
	for _, mode := range []string{"", "ALLOW_ONLY_DECRYPT"} {
		t.Run(mode, func(t *testing.T) {
			env, err := passageEnvPQC("/vault", mode)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("age", "-r", classicRecipient)
			cmd.Env = env
			output, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "refusing to encrypt to recipients that are not post-quantum") {
				t.Fatalf("legacy encryption was not rejected: %s (%v)", output, err)
			}
		})
	}
}

func TestVaultOperationsRefuseLockedVault(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{Vault: &config.Vault{
		EncryptedDir: filepath.Join(dir, "encrypted"), MountDir: filepath.Join(dir, "mount"),
	}}
	for _, args := range [][]string{
		{"policy", "plan"}, {"policy", "apply"}, {"passage", "show", "reader"},
		{"identity", "create"},
		{"secret", "insert", "gitlab", "--collection", "reader"},
		{"secret", "show", "gitlab", "--collection", "reader"},
		{"secret", "migrate", "reader/gitlab", "gitlab", "--collection", "admin", "--protection", "yubikey"},
	} {
		cmd := vaultCommand(func() (*config.Config, error) { return cfg, nil })
		cmd.SetArgs(args)
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "must be unlocked") {
			t.Fatalf("%v: expected locked vault refusal, got %v", args, err)
		}
	}
}
