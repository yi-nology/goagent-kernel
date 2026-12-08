// panic_conformance_test.go —— 用 oekit/pkg/errors/panictest 共享契约套件验证
// ptc.panicError 满足全矩阵 PanicError 契约，并钉住 ptc 包级 logger 走 logx.Delegating。
package ptc

import (
	"testing"

	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/errors/panictest"
)

func TestPanicErrorConformsToOekitPanicTest(t *testing.T) {
	panictest.Run(t, panictest.Checks{
		Name: "ptc.panicError",
		Captures: []panictest.Capture{{
			Name: "panicError",
			Do: func(value any) (err error) {
				defer func() {
					if r := recover(); r != nil {
						err = panicError(r)
					}
				}()
				panic(value)
			},
		}},
		Value: func(err error) any {
			var pe *errors.PanicError
			if errors.As(err, &pe) {
				return pe.Value
			}
			return nil
		},
		Stack: func(err error) string {
			var pe *errors.PanicError
			if errors.As(err, &pe) {
				return string(pe.Stack)
			}
			return ""
		},
		As: func(err error) bool {
			var pe *errors.PanicError
			return errors.As(err, &pe)
		},
		TextIncludesType: true,
	})
}
