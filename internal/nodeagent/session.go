package nodeagent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func rejected(err error) error {
	switch {
	case errors.Is(err, terminal.Rejection{Code: device.Conflict}):
		return errors.New("身份已有活动连接，请停止其他实例并核对会话到期时间")
	case errors.Is(err, terminal.Rejection{Code: device.Denied}), errors.Is(err, terminal.ErrSession):
		return errors.New("身份或会话被拒绝，已停止。请核对准入、强制下线、撤销、封禁或密钥轮换记录")
	case errors.Is(err, terminal.Rejection{Code: device.Expired}):
		return errors.New("消息过期，请校准系统时间")
	case errors.Is(err, device.ErrInvalid):
		return errors.New("TLS 证书或设备协议无效，请检查设备端口、域名、证书链、时钟和服务版本")
	}
	return errors.New("接入失败，请核对设备通道、身份和能力版本")
}

func enroll(ctx context.Context, dir string, s state, id terminal.Identity, input device.Enrollment, out io.Writer) error {
	if s.Phase != "new" {
		return errors.New("该身份已登记或已尝试登记，请核对服务端记录")
	}
	if _, err := device.KeyID(input.Code); err != nil {
		return errors.New("请通过标准输入提供一条有效的注册码")
	}
	send, err := s.transport()
	if err != nil {
		return err
	}
	client, err := terminal.New(id, s.Key, send, nil)
	if err != nil {
		return errConfig
	}
	// Commit the attempt before sending. A crash or lost response cannot
	// turn a consumed code into a retry on the next process start.
	s.Phase = "uncertain"
	if err := s.save(dir); err != nil {
		return err
	}
	phase, err := client.Enroll(ctx, input)
	if err != nil {
		var denied terminal.Rejection
		if errors.As(err, &denied) {
			s.Phase = "new"
			if s.save(dir) != nil {
				return errUnknown
			}
			return errors.New("登记被拒绝，请核对服务器类型、空间、公钥、版本、注册码有效期和使用记录")
		}
		if errors.Is(err, device.ErrInvalid) {
			return errors.Join(errUnknown, rejected(err))
		}
		return errUnknown
	}
	s.Phase, s.Identity, s.TypeID = phase, client.Identity(), input.TypeID
	if s.save(dir) != nil {
		return errUnknown
	}
	if phase == "pending" {
		fmt.Fprintln(out, "等待另一位管理员准入，批准后再启动")
	} else {
		fmt.Fprintln(out, "登记完成，请启动节点")
	}
	return nil
}

func pause(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type runner struct {
	dir     string
	client  *terminal.Client
	options terminal.NodeOptions
	out     io.Writer
	wait    func(context.Context, time.Duration) bool
}

// Keep the same session through short outages. After idle expiry only
// re-challenge if no administrator or other instance changed generation.
func (r runner) run(ctx context.Context) error {
	ctx, fail := context.WithCancelCause(ctx)
	defer fail(nil)
	c := r.client
	generation := c.Generation()
	var samples sampleStream
	var stopServices context.CancelFunc
	stop := func() {
		if stopServices != nil {
			stopServices()
			stopServices = nil
		}
	}
	delay := time.Second
	defer func() {
		stop()
		if c.Generation() == 0 {
			return
		}
		stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if c.Disconnect(stop) != nil {
			fmt.Fprintln(r.out, "断开未确认，请核对服务端会话")
		} else {
			fmt.Fprintln(r.out, "已断开")
		}
	}()
	for ctx.Err() == nil {
		var err error
		connecting := c.Generation() == 0
		if connecting {
			stop()
			err = c.ConnectNode(ctx, generation, r.options)
		} else {
			err = c.Renew(ctx)
			if errors.Is(err, terminal.ErrSession) {
				continue
			}
		}
		if err == nil {
			// Only a successful challenge changes the remembered generation.
			// A concurrent rejection may clear the SDK session at any time.
			if connecting {
				generation = c.Generation()
				samples = sampleStream{}
				fmt.Fprintln(r.out, "节点已连接")
			} else {
				fmt.Fprintln(r.out, "会话已续签")
			}
			if (r.options.Metrics || r.options.Diagnostics) && stopServices == nil {
				var wg sync.WaitGroup
				background, cancel := context.WithCancel(ctx)
				current := generation
				if r.options.Metrics {
					wg.Go(func() { samples.run(background, c, current) })
				}
				if r.options.Diagnostics {
					wg.Go(func() { diagnosticLoop(background, c, r.dir, current, fail) })
				}
				stopServices = func() { cancel(); wg.Wait() }
			}
			delay = time.Second
			if !r.wait(ctx, time.Minute) {
				break
			}
			continue
		}
		stop()
		if ctx.Err() != nil {
			break
		}
		if !errors.Is(err, terminal.ErrTransport) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, terminal.Rejection{Code: device.Unavailable}) {
			return rejected(err)
		}
		if delay == time.Second {
			fmt.Fprintln(r.out, "设备入口暂时不可达，正在退避重试")
		}
		if !r.wait(ctx, delay/2+rand.N(delay/2)) {
			break
		}
		delay = min(2*delay, time.Minute)
	}
	if errors.Is(context.Cause(ctx), errState) {
		return errState
	}
	return nil
}
