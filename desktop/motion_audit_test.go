package desktop

import (
	"os"
	"testing"
)

func TestConversationMotionAuditZeroJitter(t *testing.T) {
	report, err := RunMotionAudit(MotionAuditOptions{
		OutDir: os.Getenv("BRUS_MOTION_AUDIT_DIR"),
		Width:  1000,
		Height: 800,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + report.Summary())
	if !report.Passed {
		t.Fatalf("motion audit failed:\n%s", report.Summary())
	}
}
