//go:build (delivery || containers || ssh) && !(ops || complete)

package host

import remote "github.com/Yui100901/matrestra/internal/modules/ssh/app"

func attachSSHMaintenance(*remote.Service) {}
