package buildinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// protoHash is the digest of the .proto files as of version.Protocol. When it no longer
// matches, the protocol changed: raise Protocol in api/proto/version if the change is not
// compatible both ways, then record the new digest here. The nightly to stable switch gate
// compares those numbers, so an unbumped breaking change would let a downgrade through.
const protoHash = "25dd63a6683ae74792300c1e692402eecda7224e352b1f5a6434d23c55c4dd00"

func TestProtocolVersionMatchesTheProtoFiles(t *testing.T) {
	files, err := filepath.Glob("../../../api/proto/tako/v1/*.proto")
	if err != nil || len(files) == 0 {
		t.Fatalf("no proto files found: %v", err)
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		h.Write([]byte(filepath.Base(f)))
		h.Write(b)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != protoHash {
		t.Fatalf("the .proto files changed (digest %s, recorded %s).\nIf master and agents of the old and new build can no longer talk to each other, raise Protocol in api/proto/version/version.go. Then record this digest in protoHash.", got, protoHash)
	}
}
