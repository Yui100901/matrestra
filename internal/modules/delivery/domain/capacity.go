package domain

import (
	"math/big"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
)

// Keep the JSON number fields for old inventories. New clients can submit a
// decimal string if a count would lose precision in the browser.
const maxExactJSON = 1<<53 - 1

func decimal(value *int64, exact string) (*big.Int, bool) {
	if exact == "" {
		if value == nil {
			return nil, true
		}
		return big.NewInt(*value), *value >= 0
	}
	if value != nil || len(exact) > 1 && exact[0] == '0' {
		return nil, false
	}
	for i := range len(exact) {
		if exact[i] < '0' || exact[i] > '9' {
			return nil, false
		}
	}
	return new(big.Int).SetString(exact, 10)
}

func measurement(code string, n *big.Int, product int) api.DeliveryCheck {
	c := api.DeliveryCheck{Code: code, Product: product}
	if n != nil {
		if n.IsInt64() {
			v := n.Int64()
			c.Used = &v
		}
		if c.Used == nil || *c.Used > maxExactJSON {
			c.Exact = n.String()
		}
	}
	return c
}

// Keep a large numeric API input exact on the next browser edit. Do not
// change the request used by the review and idempotency checks.
func StoredEstimate(e *api.DeliveryEstimate) *api.DeliveryEstimate {
	if e == nil {
		return nil
	}
	out := *e
	out.Products = slices.Clone(e.Products)
	preserve := func(n **int64, exact *string) {
		if *n != nil && **n > maxExactJSON {
			*exact = strconv.FormatInt(**n, 10)
			*n = nil
		}
	}
	preserve(&out.ArchiveBytes, &out.ArchiveBytesExact)
	preserve(&out.SourceFiles, &out.SourceFilesExact)
	for i := range out.Products {
		p := &out.Products[i]
		preserve(&p.Bytes, &p.BytesExact)
		preserve(&p.Entries, &p.EntriesExact)
	}
	return &out
}

// Assess is informational. The only conflict is exporting artifacts from
// a build that receives job credentials, independent of their byte counts.
func Assess(e api.DeliveryEstimate, credential bool) (api.DeliveryCapacity, bool) {
	var empty api.DeliveryCapacity
	archive, ok := decimal(e.ArchiveBytes, e.ArchiveBytesExact)
	if !ok {
		return empty, false
	}
	files, ok := decimal(e.SourceFiles, e.SourceFilesExact)
	if !ok {
		return empty, false
	}
	result := api.DeliveryCapacity{Source: "manual", ProductCount: len(e.Products), Checks: []api.DeliveryCheck{
		measurement("source_bytes", archive, 0), measurement("source_files", files, 0),
	}}
	var total *big.Int
	partial := false
	for i, p := range e.Products {
		entries, ok := decimal(p.Entries, p.EntriesExact)
		if !ok {
			return empty, false
		}
		size, ok := decimal(p.Bytes, p.BytesExact)
		if !ok {
			return empty, false
		}
		if size == nil {
			partial = true
		} else {
			if total == nil {
				total = new(big.Int)
			}
			total.Add(total, size)
		}
		result.Checks = append(result.Checks, measurement("product_entries", entries, i+1))
	}
	bytes := measurement("product_bytes", total, 0)
	bytes.AtLeast = partial && total != nil
	result.Checks = append(result.Checks, bytes)
	if credential {
		count := int64(len(e.Products))
		result.Blocked = count != 0
		result.Checks = append(result.Checks, api.DeliveryCheck{Code: "build_credential", Used: &count, Blocked: result.Blocked})
	}
	return result, true
}

func jobCredential(v api.JobInventory) bool {
	return slices.ContainsFunc(v.Facts, func(f api.JobFact) bool { return f.Area == "credentials" && f.Note == "delivery" })
}

func InventoryCapacity(v api.JobInventory) *api.DeliveryCapacity {
	if v.Estimate == nil {
		return nil
	}
	result, _ := Assess(*v.Estimate, jobCredential(v)) // ValidInventory checked all counts.
	result.Source = "inventory"
	return &result
}
