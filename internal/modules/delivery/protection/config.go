// Package protection implements a fixed PostgreSQL backup and restore protocol.
// No SQL, SSH command or secret is accepted in the project's configuration.
package protection

import (
	"path"
	"regexp"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

var (
	identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]{0,62}$`)
	dbName     = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9-]{0,62}$`)
	directory  = regexp.MustCompile(`^/[a-zA-Z0-9_.-]+(/[a-zA-Z0-9_.-]+)*$`)
)

func database(d api.ProtectionDatabase) bool {
	return dbName.MatchString(d.Database) && dbName.MatchString(d.User) && d.Port > 0 && d.Port <= 65535 &&
		d.CredentialID != "" && len(d.CredentialID) <= 128 && d.Version > 0
}

// Next computes the next wall-clock occurrence in the selected IANA zone.
// Never interpret an invalid schedule as an instruction to run immediately.
func Next(c api.ProtectionConfig, now time.Time) (int64, bool) {
	if c.ProjectID == "" || c.Service == "" || c.Revision < 0 || c.RetentionDays < 1 || c.RetentionDays > 36500 ||
		!database(c.Source) || !directory.MatchString(c.Directory) || path.Clean(c.Directory) != c.Directory || len(c.Directory) > 1024 {
		return 0, false
	}
	if c.CheckTable != "" {
		if c.Verify == nil || !identifier.MatchString(c.CheckSchema) || !identifier.MatchString(c.CheckTable) {
			return 0, false
		}
	} else if c.CheckSchema != "" || c.RequireRows {
		return 0, false
	}
	targets := []api.ProjectUse{c.Source.Machine, c.Storage}
	if c.Verify != nil {
		if !database(*c.Verify) || c.Verify.CredentialID == c.Source.CredentialID {
			return 0, false
		}
		targets = append(targets, c.Verify.Machine)
	}
	seen := map[string]bool{}
	for _, t := range targets {
		if t.ProjectID != c.ProjectID || t.Target == "" || seen[t.Target] || t.Purpose != "AUTOMATE" || t.Field != "summary" {
			return 0, false
		}
		seen[t.Target] = true
	}
	if c.Cron == "" {
		_, err := calendar.NextTick("0 0 * * *", c.TimeZone, now)
		return 0, err == nil
	}
	next, err := calendar.NextTick(c.Cron, c.TimeZone, now)
	return next, err == nil
}
