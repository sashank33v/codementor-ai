package review

import (
	"context"
	ec "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"testing"
)

func TestCloudVerificationRequiresSeparateConsent(t *testing.T) {
	calls := 0
	cloud := runnerFunc(func(_ context.Context, req ec.Request) (ec.Result, error) {
		calls++
		if req.Stdin != "5\n" {
			t.Fatal("wrong input")
		}
		if req.SourceCode == "print(25)" {
			return ec.Result{Verdict: "success", Stdout: "25\n"}, nil
		}
		return ec.Result{Verdict: "runtime_error"}, nil
	})
	a := &API{cloudRunner: cloud}
	r := validRequest()
	r.Verify = true
	r.Cases = []Case{{Stdin: "5\n", Expected: "25\n"}}
	v := a.verifyCorrection(context.Background(), r, "print(25)")
	if calls != 0 || v.Status != "unavailable" || v.Reason != "external_execution_consent_required" {
		t.Fatal(calls, v)
	}
	r.CloudConsent = true
	v = a.verifyCorrection(context.Background(), r, "print(25)")
	if calls != 2 || v.Status != "passed" || v.Executor != "onlinecompiler" || v.BaselinePassed != 0 || v.Passed != 1 {
		t.Fatal(calls, v)
	}
	v = a.verifyCorrection(context.Background(), r, "")
	if calls != 2 || v.Status != "unverified" {
		t.Fatal(calls, v)
	}
	r.Verify = false
	r.Cases = nil
	if r.Validate() == nil {
		t.Fatal("consent without requested verification accepted")
	}
}

func TestCloudVerificationPreservesPrivateRunner(t *testing.T) {
	localCalls := 0
	a := &API{runner: runnerFunc(func(context.Context, ec.Request) (ec.Result, error) {
		localCalls++
		return ec.Result{Verdict: "success", Stdout: "ok"}, nil
	}), cloudRunner: runnerFunc(func(context.Context, ec.Request) (ec.Result, error) {
		t.Fatal("cloud used instead of local")
		return ec.Result{}, nil
	})}
	r := validRequest()
	r.Verify = true
	r.Cases = []Case{{Expected: "ok"}}
	v := a.verifyCorrection(context.Background(), r, "print('ok')")
	if localCalls != 2 || v.Status != "passed" || v.Executor != "" {
		t.Fatal(localCalls, v)
	}
}
