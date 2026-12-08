// durable_panic_conformance_test.go —— 用 oekit/pkg/errors/panictest 验证
// eventbus.insertStore 的 panic 隔离走 errors.Recovered 单源（保留栈与 error 身份）。
package eventbus

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/errors/panictest"
)

type panicValStore struct{ val any }

func (s panicValStore) Insert(context.Context, Event) (uint64, error) { panic(s.val) }

func TestInsertStorePanicConformsToOekitPanicTest(t *testing.T) {
	panictest.Run(t, panictest.Checks{
		Name: "eventbus.insertStore",
		Captures: []panictest.Capture{{
			Name: "insertStore",
			Do: func(value any) error {
				_, err := insertStore(context.Background(), panicValStore{val: value}, Event{})
				return err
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
