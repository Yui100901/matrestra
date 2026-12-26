CREATE INDEX notification_due_verifications ON notification_mail(next_at,seq)
 WHERE state='queued' AND kind='verify';
