package app

import "testing"

func TestAutomaticAttemptSource(t *testing.T) {
	for _, source := range []string{"WEBHOOK", "API", "CRON", "UPSTREAM", "RESOURCE_EVENT"} {
		yes, err := automaticAttempt(t.Context(), nil, "", source, "")
		if err != nil || !yes {
			t.Error(source, err)
		}
	}
	for _, source := range []string{"", "MANUAL", "DEPLOY_RETRY", "APP", "FLOW_CALL", "OTHER"} {
		yes, err := automaticAttempt(t.Context(), nil, "", source, "")
		if err != nil || yes {
			t.Error(source, err)
		}
	}
}
