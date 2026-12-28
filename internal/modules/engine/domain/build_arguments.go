package domain

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
)

func ValidBuildArguments(n api.GraphNode) bool {
	if len(n.BuildArgs) == 0 {
		return true
	}
	if n.Type != "containers.dockerfile" || n.Version != 1 || len(n.BuildArgs) > 64 {
		return false
	}
	used := map[string]bool{}
	for _, arg := range n.BuildArgs {
		if !runtimeenv.BuildName(arg.Name) || used[arg.Name] || arg.SetID == "" || len(arg.SetID) > 64 ||
			arg.Setting.ID == "" || len(arg.Setting.ID) > 64 || arg.Setting.Version <= 0 {
			return false
		}
		used[arg.Name] = true
	}
	return true
}
