// audit_panic_conformance_test.go —— 用 oekit/pkg/errors/panictest 验证
// controlplane.appendAudit 同时满足 ErrAuditorPanic 哨兵契约与 *errors.PanicError 契约。
package controlplane

import (
	"context"
	"testing"

	"github.com/oekit/pkg/errors"
	"github.com/oekit/pkg/errors/panictest"
)

type panicValAuditor struct{ val any }

func (a panicValAuditor) Append(context.Context, AuditEntry) error              { panic(a.val) }
func (a panicValAuditor) Entries(context.Context, string) ([]AuditEntry, error) { return nil, nil }

func TestAppendAuditPanicConformsToOekitPanicTest(t *testing.T) {
	panictest.Run(t, panictest.Checks{
		Name: "controlplane.appendAudit",
		Captures: []panictest.Capture{{
			Name: "appendAudit",
			Do: func(value any) error {
				err := appendAudit(context.Background(), panicValAuditor{val: value}, AuditEntry{})
				if !errors.Is(err, ErrAuditorPanic) {
					t.Fatalf("appendAudit panic 必须保留 ErrAuditorPanic 哨兵身份，got %v", err)
				}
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
