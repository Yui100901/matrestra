package domain

import (
	"slices"

	"github.com/Yui100901/matrestra/api"
)

const (
	MaxSourceBytes = 16 << 20
	MaxSourceFiles = 4096
	// Individual estimates must stay exact in the console.
	MaxEstimate = 1<<52 - 1
)

func measure(code string, used *int64, limit int64, product int, partial bool) api.DeliveryCheck {
	return api.DeliveryCheck{Code: code, Used: used, Limit: limit, Product: product,
		AtLeast: partial, Blocked: used != nil && *used > limit}
}

func SourceLimit(files int, size int64, partial bool) *api.DeliveryCheck {
	if files > MaxSourceFiles {
		count := int64(files)
		check := measure("source_files", &count, MaxSourceFiles, 0, partial)
		return &check
	}
	if size > MaxSourceBytes {
		check := measure("source_bytes", &size, MaxSourceBytes, 0, partial)
		return &check
	}
	return nil
}

// OutputLimit only accepts known dimensions. Limits come from the host, not
// the remote sender. Bytes share one budget, entries are per product.
func OutputLimit(code string, used int64, product int, partial bool) *api.DeliveryCheck {
	var check api.DeliveryCheck
	switch code {
	case "product_bytes":
		check = measure(code, &used, MaxProductBytes, 0, partial)
	case "product_entries":
		check = measure(code, &used, MaxEntries, product, partial)
	}
	if !check.Blocked || !validCount(&used) {
		return nil
	}
	return &check
}

func validCount(n *int64) bool {
	return n == nil || *n >= 0 && *n <= MaxEstimate
}

// Assess evaluates counts supplied by the user without opening a repository,
// reading a secret or running any script. Runtime enforcement remains separate.
func Assess(e api.DeliveryEstimate, credential bool) (api.DeliveryCapacity, bool) {
	var result api.DeliveryCapacity
	if !validCount(e.ArchiveBytes) || !validCount(e.SourceFiles) {
		return result, false
	}
	result.Checks = []api.DeliveryCheck{
		measure("source_bytes", e.ArchiveBytes, MaxSourceBytes, 0, false),
		measure("source_files", e.SourceFiles, MaxSourceFiles, 0, false),
	}
	var total *int64
	partial := false
	for i, p := range e.Products {
		if !validCount(p.Entries) || !validCount(p.Bytes) {
			return api.DeliveryCapacity{}, false
		}
		if p.Bytes == nil {
			partial = true
		} else {
			if total == nil {
				total = new(int64)
			}
			if *total > (1<<53-1)-*p.Bytes {
				// Preserve a representable lower bound for old clients.
				partial = true
			} else {
				*total += *p.Bytes
			}
		}
		result.Checks = append(result.Checks, measure("product_entries", p.Entries, MaxEntries, i+1, false))
	}
	result.Checks = append(result.Checks, measure("product_bytes", total, MaxProductBytes, 0, partial && total != nil))
	if credential {
		count := int64(len(e.Products))
		result.Checks = append(result.Checks, measure("build_credential", &count, 0, 0, false))
	}
	result.Blocked = slices.ContainsFunc(result.Checks, func(c api.DeliveryCheck) bool { return c.Blocked })
	return result, true
}

func InventoryCapacity(v api.JobInventory) *api.DeliveryCapacity {
	if v.Estimate == nil {
		return nil
	}
	secret := slices.ContainsFunc(v.Facts, func(f api.JobFact) bool { return f.Area == "credentials" && f.Note == "delivery" })
	result, _ := Assess(*v.Estimate, secret) // ValidInventory has checked the numeric inputs.
	return &result
}
