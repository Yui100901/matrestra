// Package domain defines the complete partition of a frozen group.
package domain

import "github.com/Yui100901/matrestra/api"

func Counts(items []api.BatchItem) api.BatchCounts {
	c := api.BatchCounts{Total: int64(len(items))}
	for _, v := range items {
		switch v.State {
		case "waiting":
			c.Waiting++
		case "queued", "sent", "received":
			c.InFlight++
		case "succeeded":
			c.Succeeded++
		case "failed":
			c.Failed++
			if v.Retryable {
				c.Retryable++
			}
		case "skipped":
			c.Skipped++
		default:
			c.Unknown++
		}
	}
	return c
}

func Outcome(c api.BatchCounts) string {
	switch {
	case c.Unknown > 0:
		return "unknown"
	case c.Total > 0 && c.Succeeded == c.Total:
		return "success"
	case c.Succeeded > 0:
		return "partial"
	case c.Failed > 0:
		return "failed"
	default:
		return "skipped"
	}
}
