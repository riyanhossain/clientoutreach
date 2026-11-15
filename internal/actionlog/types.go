package actionlog

// Action types, from architecture §6.1. Entry.Type must be one of these.
const (
	SystemStarted     = "system.started"
	SystemStopped     = "system.stopped"
	JobFailed         = "job.failed"
	JobDead           = "job.dead"
	LLMCall           = "llm.call"
	LeadFound         = "lead.found"
	LeadMerged        = "lead.merged"
	LeadStageChanged  = "lead.stage_changed" // Detail carries "from", "to" and "cause"
	LeadScored        = "lead.scored"
	SitecheckDone     = "sitecheck.done"
	EnrollmentCreated = "enrollment.created"
	EnrollmentStopped = "enrollment.stopped"
	DraftCreated      = "draft.created"
	DraftEscalated    = "draft.escalated"
	ApprovalSubmitted = "approval.submitted"
	ApprovalApproved  = "approval.approved"
	ApprovalEdited    = "approval.edited"
	ApprovalRejected  = "approval.rejected"
	ApprovalSnoozed   = "approval.snoozed"
	SendBlocked       = "send.blocked" // Reason carries the guard's reason
	SendAttempted     = "send.attempted"
	SendSucceeded     = "send.succeeded"
	SendFailed        = "send.failed"
	ReplyReceived     = "reply.received"
	ReplyClassified   = "reply.classified"
	SuppressionAdded  = "suppression.added"
	ChannelStopped    = "channel.stopped"
	ChannelResumed    = "channel.resumed"
	SettingsChanged   = "settings.changed"
)

// Results an action can have.
const (
	ResultSuccess Result = "success"
	ResultFailed  Result = "failed"
	ResultSkipped Result = "skipped"
)

func knownType(t string) bool {
	switch t {
	case SystemStarted, SystemStopped, JobFailed, JobDead, LLMCall,
		LeadFound, LeadMerged, LeadStageChanged, LeadScored, SitecheckDone,
		EnrollmentCreated, EnrollmentStopped, DraftCreated, DraftEscalated,
		ApprovalSubmitted, ApprovalApproved, ApprovalEdited, ApprovalRejected, ApprovalSnoozed,
		SendBlocked, SendAttempted, SendSucceeded, SendFailed,
		ReplyReceived, ReplyClassified, SuppressionAdded,
		ChannelStopped, ChannelResumed, SettingsChanged:
		return true
	}
	return false
}
