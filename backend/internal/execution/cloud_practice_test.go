package execution

import (
	"context"
	"errors"
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"testing"
)

func TestCloudPracticeScopeAndConsent(t *testing.T) {
	a := &API{}
	if a.practiceScope() != PrivateScope || !a.practiceModeAllowed("strict") || !a.practiceConsentAllowed(false) || a.practiceRunner() != nil {
		t.Fatal("private mode changed")
	}
	c, e := client.NewOnlineCompiler("test-key")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	a.EnableCloudPractice(NewCloudPracticeRunner(c))
	if a.practiceScope() != CloudLearningScope || a.practiceRunner() == nil || a.runner != nil || a.practiceModeAllowed("strict") || !a.practiceModeAllowed("guided") || a.practiceConsentAllowed(false) || !a.practiceConsentAllowed(true) {
		t.Fatal("cloud boundary failed")
	}
	if e := a.practiceRunner().Ready(context.Background()); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(a.practiceRunner().Ready(ctx), client.ErrUnavailable) {
		t.Fatal("canceled readiness accepted")
	}
}
