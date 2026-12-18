export const EMPHASIS_VOCABULARY = {
  error: ["Failed", "Blocked", "Broken", "Unsafe", "Rejected", "Down", "Fail", "Failing", "Error"],
  warning: ["Needs you", "Decision", "Unverified", "Partial", "Skipped", "In progress", "Pending", "At risk", "Review", "Todo", "Stale", "Draft", "Waiting", "Needs review"],
  success: ["Done", "Passed", "Observed", "Fixed", "Live", "Recommended", "Keep", "Ready", "Merged", "Safe", "Verified", "Shipped", "Approved", "Healthy", "OK", "Complete", "Completed", "Finished"],
  danger: ["Costs money", "Destructive", "Irreversible"],
  mode: ["Brainstorm", "Investigate", "Preview", "Implement", "Qualify"],
  owner: ["Owned", "Shared", "Foreign"],
} as const

export const EMPHASIS_CONTEXT_WORDS = ["Inferred", "New", "Changed", "Optional"] as const

export const EMPHASIS_SYNONYMS: Record<string, string> = {
  complete: "Done", completed: "Done", ok: "Done", finished: "Done", pass: "Passed",
  fail: "Failed", failing: "Failed", error: "Failed", waiting: "Pending", "needs review": "Review",
}
