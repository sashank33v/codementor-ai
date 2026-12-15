package question

import (
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"github.com/sashank33v/codementor-ai/backend/internal/execution"
	"testing"
)

func TestCloudReferenceConsentAndScope(t *testing.T) {
	a := &API{}
	if a.executionScope() != execution.PrivateScope || !a.executionConsentAllowed(Request{}) {
		t.Fatal("private behavior changed")
	}
	c, e := client.NewOnlineCompiler("test-key")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	a.EnableCloudPractice(execution.NewCloudPracticeRunner(c))
	if a.executionScope() != execution.CloudLearningScope || a.executionConsentAllowed(Request{}) || !a.executionConsentAllowed(Request{CloudConsent: true}) {
		t.Fatal("cloud consent boundary failed")
	}
}
