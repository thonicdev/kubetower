package runtimeinspect

import (
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/extension"
)

// The pinned image is the published repository's, by digest: a build with no
// default leaves every cluster without a tool container.
func TestTheToolsImageIsPinnedByDigest(t *testing.T) {
	if !extension.PinnedImage(defaultToolsImage) || !strings.HasPrefix(defaultToolsImage, toolsRepository+"@sha256:") {
		t.Errorf("%q is not %s@sha256:<64 hex>", defaultToolsImage, toolsRepository)
	}
}

func TestOnlyADigestIsAPin(t *testing.T) {
	for _, ref := range []string{toolsRepository, toolsRepository + ":0.6.0", toolsRepository + "@sha256:abc",
		toolsRepository + ":0.6.0@sha256:" + strings.Repeat("a", 63)} {
		if extension.PinnedImage(ref) {
			t.Errorf("%q passed as a pin", ref)
		}
	}
	if !extension.PinnedImage(toolsRepository + "@sha256:" + strings.Repeat("a", 64)) {
		t.Error("a digest was refused")
	}
}
