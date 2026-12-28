//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Count real SQLite statements issued by the entire authenticated command,
// including IAM grant loading and channel gates. Keep login and fixture writes
// on the original connection, outside the measurement.
type measuredOverview struct {
	access.Authority
	reader *sql.DB
}

func (m measuredOverview) Run(ctx context.Context, action, permission string, do access.Command) error {
	return m.Authority.Run(ctx, action, permission, m.measured(do))
}

func (m measuredOverview) LocalRead(ctx context.Context, action, permission string, do access.Command) error {
	return m.Authority.LocalRead(ctx, action, permission, m.measured(do))
}

func (m measuredOverview) measured(do access.Command) access.Command {
	return func(ctx context.Context, _ *sql.Tx, a access.Subject) error {
		tx, err := m.reader.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		return do(ctx, tx, a)
	}
}

type overviewConnector struct {
	driver  driver.Driver
	path    string
	queries int
}

func (c *overviewConnector) Driver() driver.Driver { return c.driver }
func (c *overviewConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.driver.Open(c.path)
	if err != nil {
		return nil, err
	}
	return overviewConnection{conn, c}, nil
}

type overviewConnection struct {
	driver.Conn
	meter *overviewConnector
}

func (c overviewConnection) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.meter.queries++
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
}

func TestHTTPSDeviceOverviewQueryCount(t *testing.T) {
	h, s := overviewFixture(t)
	_, actor, _ := h.operator(t, "reviewer", "identity.read", "telemetry.read", "telemetry.events", "events.read", "events.subscribe", "notices.read")
	journal := eventService(h.runtime())
	c := &overviewConnector{driver: h.db.Read().Driver()}
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&c.path); err != nil {
		t.Fatal(err)
	}
	reader := sql.OpenDB(c)
	defer reader.Close()
	s.Authority = measuredOverview{s.Authority, reader}
	service := nodeService(h.roleLab)
	ty := api.NodeType{ID: h.node.TypeID, Version: h.node.Version}
	small := 0
	measured := *journal
	measured.Authority = measuredOverview{journal.Authority, reader}
	subscriptionQueries := 0
	for i := 1; i <= 64; i++ {
		n := h.node
		if i > 1 {
			n = addNode(t, service, h.manager, ty, fmt.Sprintf("探头%03d", i))
		}
		if _, err := journal.Follow(actor, api.Follow{NodeID: n.ID, NodeRevision: n.Revision, Field: "property.temperature", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		if i != 2 && i != 64 {
			continue
		}
		c.queries = 0
		subs, err := measured.MySubscriptions(actor, api.SubscriptionQuery{})
		if err != nil || subs.Active != i || subs.Matched != i || len(subs.Items) != min(i, 12) || (subs.Next > 0) != (i > 12) {
			t.Fatal(i, subs, err)
		}
		t.Logf("%d subscriptions: %d SQL queries", i, c.queries)
		if i == 2 {
			subscriptionQueries = c.queries
		} else if c.queries != subscriptionQueries || subscriptionQueries < 4 {
			t.Fatal("subscription query growth", subscriptionQueries, c.queries)
		}
		c.queries = 0
		p, err := s.Overview(actor, api.DeviceOverviewQuery{})
		if err != nil || p.Devices != i || p.Access.Pending != i-1 || *p.Subscriptions != i || len(p.Items) != min(30, i) {
			t.Fatal(i, p, err)
		}
		t.Logf("%d devices and subscriptions: %d SQL queries", i, c.queries)
		if i == 2 {
			small = c.queries
			if small < 6 {
				t.Fatal("missing SQL instrumentation", small)
			}
		} else if c.queries != small || p.Next != 30 {
			t.Fatal("device-dependent SQL or pagination", small, c.queries, p.Next)
		}
	}
	last, err := measured.MySubscriptions(actor, api.SubscriptionQuery{Offset: 60})
	if err != nil || last.Active != 64 || last.Next != 0 || len(last.Items) != 4 {
		t.Fatal(last, err)
	}
	p, err := s.Overview(actor, api.DeviceOverviewQuery{Offset: 60})
	if err != nil || p.Next != 0 || p.Matched != 64 || len(p.Items) != 4 || *p.Subscriptions != 64 {
		t.Fatal(p, err)
	}
	p, err = s.Overview(actor, api.DeviceOverviewQuery{SummaryOnly: true, Filter: "pending"})
	if err != nil || p.Next != 0 || p.Matched != 63 || len(p.Items) != 0 || *p.Subscriptions != 64 {
		t.Fatal(p, err)
	}
}
