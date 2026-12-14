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

// R3 action types, from architecture-fleet §13.2.
const (
	MailboxAdded           = "mailbox.added"
	MailboxRemoved         = "mailbox.removed"
	MailboxPaused          = "mailbox.paused" // Reason carries the pause reason
	MailboxResumed         = "mailbox.resumed"
	PreflightChecked       = "preflight.checked"
	PreflightTestSent      = "preflight.test_sent"
	PreflightTestConfirmed = "preflight.test_confirmed"
	MailserverChecked      = "mailserver.checked"
	CampaignTrustChanged   = "campaign.trust_changed"
	DraftChecked           = "draft.checked"
)

// R4 action types, from architecture-fleet §14.3. Their Detail holds counts
// only, and a strategy.* row names its version by strategy_id and version.
const (
	StrategyProposed  = "strategy.proposed"
	StrategyEdited    = "strategy.edited"
	StrategyApproved  = "strategy.approved"
	StrategyDiscarded = "strategy.discarded"
	StrategyFailed    = "strategy.failed"
	StrategyApplied   = "strategy.applied"
	EvidenceGathered  = "evidence.gathered"
	SourceSearched    = "source.searched"
	SourcePageRead    = "source.page_read"
)

// R5 action types, from architecture-fleet §15.4.
const (
	PostDrafted   = "post.drafted"
	PostApproved  = "post.approved"
	PostEdited    = "post.edited"
	PostRejected  = "post.rejected"
	PostCancelled = "post.cancelled"
	PostPublished = "post.published"
	PostFailed    = "post.failed"
)

// R6 action types, from architecture-fleet §16.9. Detail names the signal by
// signal_id and kind, never its text, address or handle.
const SignalRecorded = "signal.recorded"

// R7 action types, from architecture-fleet §17.5. Detail holds counts and ids
// only, never a brief, a message or a reason.
const (
	ExperimentStarted   = "experiment.started"
	ExperimentEnded     = "experiment.ended"
	ReviewWritten       = "review.written"
	SuggestionMade      = "suggestion.made"
	SuggestionApplied   = "suggestion.applied"
	SuggestionDismissed = "suggestion.dismissed"
	SuggestionStale     = "suggestion.stale"
)

// R9 action types, from architecture-r9 §10. An alert.emailed row names
// its mailbox and domain, never the owner's address or the alerts; a
// lead.verified row holds the verdict and counts, never page text.
const (
	AlertEmailed = "alert.emailed"
	LeadVerified = "lead.verified"
)

// R10 action types, from architecture-r10 §10. A lead.noted row's Detail
// carries text, the owner's own words about the lead: like a stage change's
// cause, it is the one Detail that holds free text.
const LeadNoted = "lead.noted"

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
		ChannelStopped, ChannelResumed, SettingsChanged,
		MailboxAdded, MailboxRemoved, MailboxPaused, MailboxResumed,
		PreflightChecked, PreflightTestSent, PreflightTestConfirmed, MailserverChecked,
		CampaignTrustChanged, DraftChecked,
		StrategyProposed, StrategyEdited, StrategyApproved, StrategyDiscarded, StrategyFailed, StrategyApplied,
		EvidenceGathered, SourceSearched, SourcePageRead,
		PostDrafted, PostApproved, PostEdited, PostRejected, PostCancelled, PostPublished, PostFailed,
		SignalRecorded,
		ExperimentStarted, ExperimentEnded, ReviewWritten,
		SuggestionMade, SuggestionApplied, SuggestionDismissed, SuggestionStale,
		AlertEmailed, LeadVerified,
		LeadNoted:
		return true
	}
	return false
}
