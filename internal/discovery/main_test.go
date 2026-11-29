package discovery

import (
	"os"
	"testing"

	"github.com/TheFranconianCoder/tachograph/internal/testutil"
)

func TestMain(m *testing.M) {
	testutil.ApplyGitEnv()
	os.Exit(m.Run())
}
