package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type IncidentSource struct {
	Point  string
	Lookup func(context.Context, *sql.Tx, access.Subject, string) (api.ServiceIncidentActivity, error)
	Nearby func(context.Context, *sql.Tx, access.Subject, api.ServiceAddress, bool, int64, int64) ([]api.ServiceIncidentActivity, error)
}

type IncidentDirectory interface {
	ObjectRecipients(context.Context, *sql.Tx, ...access.ObjectCheck) ([]api.Recipient, error)
	CoversObjectScope(context.Context, *sql.Tx, string, api.Scope) bool
}

// Providers are optional. They must check exact live task, project and
// machine access in this transaction before returning any summary.
type Incidents struct {
	access.Runtime
	People  IncidentDirectory
	Sources map[string]IncidentSource
	Host    func(context.Context, *sql.Tx, access.Subject, string) (int64, error)
}

func NewIncidents(rt access.Runtime) *Incidents {
	people, _ := rt.Authority.(IncidentDirectory)
	return &Incidents{Runtime: rt, People: people, Sources: map[string]IncidentSource{}}
}

type incidentEntry struct {
	record api.ServiceIncidentRecord
	task   api.ServiceIncidentTask
}

type episode struct {
	api.ServiceIncidentCase
	incident api.ServiceIncident
	location api.ServiceAddress
	entries  []incidentEntry
	names    map[string]string
	nearby   []string
}

func (e *episode) label(id string) string {
	if id == "" {
		return ""
	}
	if name := e.names[id]; name != "" {
		return name
	}
	return "其他成员"
}

func (s *Incidents) episode(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ServiceIncidentRef) (*episode, error) {
	sc := contract.Scope(ref.ServiceID)
	if err := s.Demand(ctx, tx, "services.read", sc); err != nil {
		return nil, err
	}
	r, err := get(ctx, tx, a.Space, ref.ServiceID)
	if err != nil {
		return nil, err
	}
	e := &episode{names: map[string]string{a.Member: "本人"}}
	e.ServiceIncidentRef = ref
	e.Candidates, e.TaskSources, e.History = []api.Recipient{}, []string{}, []api.ServiceIncidentRecord{}
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT incident FROM service_incidents WHERE space_id=? AND service_id=? AND id=?",
		a.Space, ref.ServiceID, ref.IncidentID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, access.ErrDenied
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &e.incident); err != nil {
		return nil, err
	}
	if e.incident.ID != ref.IncidentID {
		return nil, access.ErrDenied
	}
	for _, addr := range r.policy.Addresses {
		if addr.ID == e.incident.Target {
			e.location = addr
			break
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT revision,action,actor,previous_owner,owner,note,task_source,task_id,at
 FROM service_case_history WHERE space_id=? AND incident_id=? ORDER BY revision DESC`, a.Space, ref.IncidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h incidentEntry
		v := &h.record
		if err := rows.Scan(&v.Revision, &v.Action, &v.Actor, &v.Previous, &v.Owner, &v.Note, &h.task.Source, &h.task.ID, &v.At); err != nil {
			return nil, err
		}
		e.entries = append(e.entries, h)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(e.entries) > 0 {
		last := e.entries[0].record
		e.Revision, e.Owner = last.Revision, last.Owner
		if last.Action == "review" {
			e.ReviewedAt = last.At
		}
	}
	if e.incident.State == "recovered" {
		e.RecoveredAt = e.incident.ClosedAt
	}
	switch {
	case e.ReviewedAt > 0:
		e.State = "reviewed"
	case e.incident.State == "retired":
		e.State = "retired"
	case e.RecoveredAt > 0:
		e.State = "recovered"
	case e.Owner != "":
		e.State = "handling"
	default:
		e.State = "unclaimed"
	}
	edit := a.Person != "" && s.Demand(ctx, tx, "services.manage", sc) == nil
	active := edit && e.ReviewedAt == 0 && e.State != "retired"
	e.CanClaim = active && e.Owner == ""
	// A scoped manager cannot take another operator's active case. A
	// manager for every service can reassign an unavailable owner.
	e.CanManage = active && (e.Owner == a.Member || s.People != nil && s.People.CoversObjectScope(ctx, tx, "services.manage", contract.Scope("*")))
	if edit && e.location.Source == "ssh" && e.location.SourceRevision > 0 && s.Host != nil {
		revision, err := s.Host(ctx, tx, a, e.location.Target)
		e.CanHost = err == nil && revision == e.location.SourceRevision
	}
	if edit && s.People != nil && s.Check(ctx, tx, "iam.members") == nil {
		people, err := s.People.ObjectRecipients(ctx, tx, access.ObjectCheck{Point: "services.read", Target: sc}, access.ObjectCheck{Point: "services.manage", Target: sc})
		if err != nil {
			return nil, err
		}
		for _, person := range people {
			if person.ID != a.Member {
				e.names[person.ID] = person.DisplayName
			}
			if e.CanManage && person.ID != e.Owner && person.ID != a.Member {
				e.Candidates = append(e.Candidates, person)
			}
		}
	}
	for key, source := range s.Sources {
		// ScopeFilter rejects disabled modules and missing grants. The
		// adapter still has to check every concrete object it contributes.
		if _, err := s.ScopeFilter(ctx, tx, source.Point); err != nil {
			continue
		}
		if source.Lookup != nil {
			e.TaskSources = append(e.TaskSources, key)
		}
		if source.Nearby != nil {
			e.nearby = append(e.nearby, key)
		}
	}
	slices.Sort(e.TaskSources)
	slices.Sort(e.nearby)
	return e, nil
}

func (s *Incidents) linked(ctx context.Context, tx *sql.Tx, a access.Subject, e *episode, task api.ServiceIncidentTask) (*api.ServiceIncidentActivity, error) {
	if !incidentTaskID.MatchString(task.ID) || !slices.Contains(e.TaskSources, task.Source) {
		return nil, access.ErrDenied
	}
	item, err := s.Sources[task.Source].Lookup(ctx, tx, a, task.ID)
	if errors.Is(err, access.ErrConflict) || errors.Is(err, sql.ErrNoRows) {
		return nil, access.ErrDenied
	}
	if err != nil {
		return nil, err
	}
	if item.ID != task.ID {
		return nil, access.ErrDenied
	}
	item.Source, item.Relation = task.Source, "response"
	item.Actor = e.label(item.Actor)
	item.At = max(item.StartedAt, item.FinishedAt)
	item.Evidence = []api.ServiceIncidentEvidence{}
	return &item, nil
}

func (s *Incidents) project(ctx context.Context, tx *sql.Tx, a access.Subject, e *episode) (api.ServiceIncidentCase, error) {
	out := e.ServiceIncidentCase
	out.Owner = e.label(out.Owner)
	for _, h := range e.entries {
		v := h.record
		v.Actor, v.Previous, v.Owner = e.label(v.Actor), e.label(v.Previous), e.label(v.Owner)
		if h.task.ID != "" {
			task, err := s.linked(ctx, tx, a, e, h.task)
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return api.ServiceIncidentCase{}, err
			}
			v.Task = task
		}
		out.History = append(out.History, v)
	}
	if !out.CanManage {
		out.TaskSources = []string{}
	}
	return out, nil
}

func (s *Incidents) Detail(ctx context.Context, ref api.ServiceIncidentRef) (api.ServiceIncidentCase, error) {
	var out api.ServiceIncidentCase
	err := s.LocalRead(ctx, "services.incident_detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		e, err := s.episode(ctx, tx, a, ref)
		if err != nil {
			return err
		}
		out, err = s.project(ctx, tx, a, e)
		return err
	})
	if err != nil {
		return api.ServiceIncidentCase{}, err
	}
	return out, nil
}

var incidentTaskID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)
var sensitiveNote = regexp.MustCompile(`(?i)(-----BEGIN|bearer\s+|(?:password|passwd|token|secret|authorization|api[_-]?key|密码|密钥|口令)["']?\s*[:：=]|://[^/\s]+:[^/\s]+@|gh[pousr]_|github_pat_|AKIA[A-Z0-9]{16})`)

func (s *Incidents) Apply(ctx context.Context, in api.ServiceIncidentApply) (api.ServiceIncidentCase, error) {
	var out api.ServiceIncidentCase
	err := s.Run(ctx, "services.incident_apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "services.manage", contract.Scope(in.ServiceID)); err != nil {
			return err
		}
		e, err := s.episode(ctx, tx, a, in.ServiceIncidentRef)
		if err != nil {
			return err
		}
		if in.Revision != e.Revision || e.ReviewedAt != 0 || e.State == "retired" {
			return access.ErrConflict
		}
		note := strings.TrimSpace(in.Note)
		if utf8.RuneCountInString(note) > 500 || sensitiveNote.MatchString(note) || strings.IndexFunc(note, func(c rune) bool { return unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t' }) >= 0 {
			return access.ErrInvalid
		}
		if in.Action != "claim" && !e.CanManage {
			return access.ErrDenied
		}
		if in.Action != "transfer" && (in.OwnerID != "" || in.OwnerRevision != 0) {
			return access.ErrInvalid
		}
		owner := e.Owner
		switch in.Action {
		case "claim":
			if !e.CanClaim {
				return access.ErrConflict
			}
			if note != "" || in.Task != nil {
				return access.ErrInvalid
			}
			owner = a.Member
		case "transfer":
			if note == "" || in.OwnerID == "" || in.OwnerID == owner {
				return access.ErrInvalid
			}
			if !slices.ContainsFunc(e.Candidates, func(r api.Recipient) bool { return r.ID == in.OwnerID && r.Revision == in.OwnerRevision }) {
				return access.ErrDenied
			}
			owner = in.OwnerID
		case "note":
			if note == "" && in.Task == nil {
				return access.ErrInvalid
			}
		case "review":
			if e.RecoveredAt == 0 {
				return access.ErrConflict
			}
		default:
			return access.ErrInvalid
		}
		var task api.ServiceIncidentTask
		if in.Task != nil {
			task = *in.Task
			if _, err := s.linked(ctx, tx, a, e, task); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO service_case_history(space_id,incident_id,revision,action,actor,previous_owner,owner,note,task_source,task_id,at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(space_id,incident_id,revision) DO NOTHING`,
			a.Space, in.IncidentID, e.Revision+1, in.Action, a.Member, e.Owner, owner, note, task.Source, task.ID, s.Bus.Now().UnixMilli())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return access.ErrConflict
		}
		if err = s.Audit(ctx, tx, a, "services.incident."+in.Action, in.IncidentID); err != nil {
			return err
		}
		e, err = s.episode(ctx, tx, a, in.ServiceIncidentRef)
		if err != nil {
			return err
		}
		out, err = s.project(ctx, tx, a, e)
		return err
	})
	if err != nil {
		return api.ServiceIncidentCase{}, err
	}
	return out, nil
}
