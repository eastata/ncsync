package transfer

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"ncsync/internal/state"
)

func TestSourceIdentityIsStableAndBoundToEnrollmentAndDAVRoot(t *testing.T) {
	identity := state.Identity{
		MirrorID: "mirror-fixture", SourceURL: "https://cloud.example.test",
		Account: "alice", RemoteRoot: "/files/alice",
	}
	first, err := sourceIdentity(identity, "https://cloud.example.test/dav/root")
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := sourceIdentity(identity, "https://cloud.example.test/dav/root")
	if err != nil {
		t.Fatal(err)
	}
	if first != repeated || len(first) != sha256.Size*2 {
		t.Fatalf("source identity is not stable SHA-256 hex: %q, %q", first, repeated)
	}
	changed := identity
	changed.Account = "bob"
	other, err := sourceIdentity(changed, "https://cloud.example.test/dav/root")
	if err != nil {
		t.Fatal(err)
	}
	if first == other {
		t.Fatal("different enrolled account produced the same source identity")
	}
	if _, err := sourceIdentity(state.Identity{}, ""); err == nil {
		t.Fatal("incomplete source identity accepted")
	}
}

func TestNewServerChecksumSelectsStrongestSupportedDigest(t *testing.T) {
	data := []byte("fixture payload")
	md5Sum := md5.Sum(data)
	sha1Sum := sha1.Sum(data)
	sha256Sum := sha256.Sum256(data)
	checksum, err := newServerChecksum(
		"MD5:" + hex.EncodeToString(md5Sum[:]) +
			" SHA1:" + hex.EncodeToString(sha1Sum[:]) +
			" SHA-256:" + hex.EncodeToString(sha256Sum[:]) +
			" UNKNOWN:ignored",
	)
	if err != nil {
		t.Fatal(err)
	}
	if checksum.algorithm != "SHA256" {
		t.Fatalf("selected checksum = %q, want SHA256", checksum.algorithm)
	}
	checksum.write(data)
	if err := checksum.verify(); err != nil {
		t.Fatalf("valid checksum rejected: %v", err)
	}

	checksum.reset()
	checksum.write([]byte("tampered"))
	if err := checksum.verify(); err == nil {
		t.Fatal("mismatched checksum accepted")
	}
}

func TestNewServerChecksumRejectsMalformedAndConflictingMetadata(t *testing.T) {
	valid := hex.EncodeToString(make([]byte, sha256.Size))
	conflicting := sha256.Sum256([]byte("different"))
	for _, value := range []string{
		"SHA256",
		"SHA256:xyz",
		"SHA256:00",
		"SHA256:" + valid + " SHA-256:" + hex.EncodeToString(conflicting[:]),
	} {
		if _, err := newServerChecksum(value); err == nil {
			t.Errorf("malformed checksum %q accepted", value)
		}
	}
}

func TestValidatorIfStrongOmitsWeakValidators(t *testing.T) {
	if got := validatorIfStrong(`"revision"`, true); got != `"revision"` {
		t.Fatalf("strong validator = %q", got)
	}
	if got := validatorIfStrong(`W/"revision"`, false); got != "" {
		t.Fatalf("weak validator retained: %q", got)
	}
}
