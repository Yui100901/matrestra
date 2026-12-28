//go:build notifications || complete || apigen

package api

// Keep the optional SMTP route catalogue out of packages without mail.
// The web generator needs all contracts before it filters each assembly.
func init() {
	Endpoints = append(Endpoints, []Endpoint{
		{"notificationInbox", "POST", "/api/v1/notifications/inbox", NotificationInboxPage{}, NotificationInboxQuery{}},
		{"notificationRead", "POST", "/api/v1/notifications/inbox/read", NotificationInboxPage{}, NotificationRead{}},
		{"notificationSubscription", "PUT", "/api/v1/notifications/inbox/subscription", NotificationInboxPage{}, NotificationSubscription{}},
		{"smtpSettings", "GET", "/api/v1/notifications/smtp", SMTP{}, nil},
		{"smtpPreview", "POST", "/api/v1/notifications/smtp/preview", SMTPImpact{}, SMTP{}},
		{"smtpReview", "POST", "/api/v1/notifications/smtp/review", Ticket{}, SMTPReview{}},
		{"smtpApply", "PUT", "/api/v1/notifications/smtp", SMTP{}, SMTPApply{}},
		{"smtpTest", "POST", "/api/v1/notifications/smtp/test", MailItem{}, SMTPTest{}},
		{"emailProfile", "GET", "/api/v1/notifications/email", EmailProfile{}, nil},
		{"emailPreferences", "PUT", "/api/v1/notifications/email", EmailProfile{}, EmailPreferences{}},
		{"emailReview", "POST", "/api/v1/notifications/email/verify-review", Ticket{}, EmailReview{}},
		{"emailRequest", "POST", "/api/v1/notifications/email/verify-request", EmailProfile{}, EmailRequest{}},
		{"emailVerify", "POST", "/api/v1/notifications/email/verify-confirm", EmailProfile{}, EmailVerify{}},
		{"mailHistory", "POST", "/api/v1/notifications/deliveries", MailPage{}, MailQuery{}},
		{"mailReview", "POST", "/api/v1/notifications/reconcile/review", Ticket{}, MailDecisionReview{}},
		{"mailApply", "POST", "/api/v1/notifications/reconcile/apply", MailItem{}, MailDecisionApply{}},
	}...)
}
