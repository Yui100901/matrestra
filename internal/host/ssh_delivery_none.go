//go:build (ops || ssh) && !(delivery || containers || complete)

package host

import remote "github.com/Yui100901/matrestra/internal/modules/ssh/app"

func attachSSHDelivery(*remote.Service) {}
