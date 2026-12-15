package execution

import (
	"context"
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
)

const CloudLearningScope = "cloud_learning"
const PrivateScope = "private"

// CloudPracticeRunner is only for consented educational execution. Ready checks
// local capacity, not upstream reachability; execution errors remain authoritative.
type CloudPracticeRunner struct{ executor *client.OnlineCompiler }

func NewCloudPracticeRunner(executor *client.OnlineCompiler) *CloudPracticeRunner {
	return &CloudPracticeRunner{executor: executor}
}
func (r *CloudPracticeRunner) Ready(ctx context.Context) error {
	if r == nil || r.executor == nil || ctx.Err() != nil {
		return client.ErrUnavailable
	}
	return r.executor.CheckLearningBudget(5)
}
func (r *CloudPracticeRunner) Execute(ctx context.Context, req client.Request) (client.Result, error) {
	if r == nil || r.executor == nil {
		return client.Result{}, client.ErrUnavailable
	}
	return r.executor.Execute(ctx, req)
}
func (a *API) EnableCloudPractice(runner *CloudPracticeRunner) { a.cloudPractice = runner }
func (a *API) practiceRunner() Runner {
	if a.runner != nil {
		return a.runner
	}
	if a.cloudPractice != nil {
		return a.cloudPractice
	}
	return nil
}
func (a *API) practiceScope() string {
	if a.runner == nil && a.cloudPractice != nil {
		return CloudLearningScope
	}
	return PrivateScope
}
func (a *API) practiceModeAllowed(mode string) bool {
	return a.practiceScope() != CloudLearningScope || mode == "guided"
}
func (a *API) practiceConsentAllowed(consent bool) bool {
	return a.practiceScope() != CloudLearningScope || consent
}
