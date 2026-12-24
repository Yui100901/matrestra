package api

// WeekQuery selects a local date. The response covers Monday to the
// following Monday in Zone, even across daylight-saving transitions.
type WeekQuery struct {
	Day  string `json:"day"`
	Zone string `json:"zone"`
}
type Schedule struct {
	ID       string   `json:"id"`
	Parent   string   `json:"parent"`
	Revision int64    `json:"revision"`
	Name     string   `json:"name"`
	Targets  []string `json:"targets"`
	Enabled  bool     `json:"enabled"`
	Cron     string   `json:"cron"`
	Zone     string   `json:"zone"`
	Starts   []int64  `json:"starts"`
	End      int64    `json:"end"`
}
type ScheduleWeek struct {
	Days    []int64    `json:"days"`
	Items   []Schedule `json:"items"`
	Limited bool       `json:"limited"`
}
