package team

import (
	"slices"

	"github.com/openmodu/onecatch/internal/domain/harnesses"
)

// ToolIDs puts the preferred team tool first without reordering the workbench.
func ToolIDs() []string {
	ids := harnesses.IDs()
	if i := slices.Index(ids, "agy"); i > 0 {
		copy(ids[1:i+1], ids[:i])
		ids[0] = "agy"
	}
	return ids
}

// ValidTools accepts a primary and one optional, distinct fallback. Settings
// carry catalog IDs only, never host paths or command-line arguments.
func ValidTools(order []string) bool {
	if len(order) == 0 || len(order) > 2 || !harnesses.IsKnown(order[0]) {
		return false
	}
	return len(order) == 1 || order[0] != order[1] && harnesses.IsKnown(order[1])
}
