package linkedin

import "regexp"

// Every address, path and selector the flows use is here, so a change in
// LinkedIn's layout is one edit. They are modelled on LinkedIn's public
// markup and proved only against the synthetic pages in testdata: the
// owner's read_only period is their first meeting with real pages, and a
// page these don't match stops the account as page_changed.

const (
	host             = "www.linkedin.com"
	feedURL          = "https://www.linkedin.com/feed/"
	searchURL        = "https://www.linkedin.com/search/results/content/"
	notificationsURL = "https://www.linkedin.com/notifications/"
	messagingURL     = "https://www.linkedin.com/messaging/"
	threadPath       = "/messaging/thread/"
)

var (
	// postPath is a post's own page; its urn is the post's external id.
	postPath = regexp.MustCompile(`^/feed/update/(urn:li:(?:activity|share|ugcPost):\d+)/?$`)
	// handlePattern is a person's handle: their profile's path, in/<id>.
	handlePattern = regexp.MustCompile(`^in/[\p{L}\p{N}_-]+$`)
)

// stops are the pages that stop the account (R6-4): by the address's path,
// then by content.
var stops = []struct {
	reason string
	paths  []string
	marks  []string
}{
	{"login", []string{"/login", "/uas/login", "/authwall", "/signup"}, []string{"form.login__form", ".authwall-join-form"}},
	{"verification", []string{"/checkpoint/"}, []string{"form#email-pin-challenge", "#captcha-internal"}},
	{"warning", nil, []string{".unusual-activity-notice"}},
}

const (
	// signedIn is the account's own menu in the top bar.
	signedIn = ".global-nav__me"

	// itemTime is any item's time, in its datetime attribute.
	itemTime = "time[datetime]"

	// A search's results, and a post's own page. A post is found again by
	// its urn.
	searchList     = ".search-results-container"
	post           = "div.feed-shared-update-v2"
	postID         = "data-urn"
	postAuthor     = ".update-components-actor__title"
	postAuthorLink = "a.update-components-actor__meta-link"
	postText       = ".update-components-text"

	// Notifications: replies to the account's comments and accepted
	// invitations. A card is found again by its urn.
	notificationList = ".nt-card-list"
	replyCard        = "article.nt-card.nt-card--comment-reply"
	acceptedCard     = "article.nt-card.nt-card--invitation-accepted"
	cardID           = "data-urn"
	cardActor        = "a.nt-card__actor"
	cardText         = ".nt-card__text"
	cardPost         = "a.nt-card__post"

	// Messaging: the list of conversations, and one conversation.
	conversationList = ".msg-conversations-container__conversations-list"
	conversationLink = "li.msg-conversation-listitem a.msg-conversation-listitem__link"
	conversationTime = "li.msg-conversation-listitem time[datetime]"
	threadPerson     = "a.msg-thread__link-to-profile"
	threadName       = ".msg-entity-lockup__entity-title"

	// A message in a conversation, found again by its urn. One from the
	// other person carries messageFromOther among its classes.
	messageEvent     = "div.msg-s-event-listitem"
	messageID        = "data-event-urn"
	messageFromOther = "msg-s-event-listitem--other"
	messageBody      = ".msg-s-event-listitem__body"

	// Commenting, on a post's own page.
	commentBox    = ".comments-comment-box .ql-editor[contenteditable=true]"
	commentSubmit = ".comments-comment-box button.comments-comment-box__submit-button"

	// Connecting, from a profile.
	connectButton  = ".pvs-profile-actions button[data-control-name=connect]"
	addNoteButton  = `button[aria-label="Add a note"]`
	noteBox        = "textarea#custom-message"
	noNotesLeft    = ".modal-upsell"
	sendInvitation = `button[aria-label="Send invitation"]`

	// Messaging, from a profile, in the conversation box it opens.
	messageButton    = ".pvs-profile-actions button.message-anywhere-button"
	messageRecipient = ".msg-overlay-bubble-header__title a"
	messageBox       = "div.msg-form__contenteditable[contenteditable=true]"
	messageSend      = "button.msg-form__send-button"
)
