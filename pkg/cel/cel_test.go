package cel

import (
	"testing"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/decls"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"gotest.tools/v3/assert"
)

func TestCelEvaluate(t *testing.T) {
	env, _ := cel.NewEnv(
		cel.VariableDecls(
			decls.NewVariable("key", types.StringType),
		),
	)
	data := map[string]any{"key": "value"}

	// Test a valid expression
	val, err := evaluate("key == 'value'", env, data)
	assert.NilError(t, err)
	assert.Equal(t, ref.Val(val), val)

	// Test an invalid expression
	_, err = evaluate("invalid expression", env, data)
	assert.ErrorContains(t, err, "failed to parse expression")
}

func TestValue(t *testing.T) {
	tests := []struct {
		name        string
		expr        string
		body        map[string]any
		headers     map[string]string
		pacParams   map[string]string
		changedFiles map[string]any
		wantValue   any
		wantErr     string
	}{
		{
			name:        "valid body query",
			expr:        "body.key == 'value'",
			body:        map[string]any{"key": "value"},
			headers:     map[string]string{"header": "value"},
			pacParams:   map[string]string{"param": "value"},
			changedFiles: map[string]any{"file": "value"},
		},
		{
			name:        "valid pac-only query with nil body",
			expr:        "pac.param",
			body:        nil,
			headers:     map[string]string{"header": "value"},
			pacParams:   map[string]string{"param": "value"},
			changedFiles: map[string]any{"file": "value"},
			wantValue:   "value",
		},
		{
			name:        "valid pac-only query with stack params",
			expr:        "stack_target_branch == 'main'",
			body:        nil,
			headers:     map[string]string{"header": "value"},
			pacParams:   map[string]string{"stack_target_branch": "main"},
			changedFiles: map[string]any{"file": "value"},
			wantValue:   true,
		},
		{
			name:        "invalid expression",
			expr:        "invalid query",
			body:        map[string]any{"key": "value"},
			headers:     map[string]string{"header": "value"},
			pacParams:   map[string]string{"param": "value"},
			changedFiles: map[string]any{"file": "value"},
			wantErr:     "failed to parse expression",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, err := Value(tt.expr, tt.body, tt.headers, tt.pacParams, tt.changedFiles)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			assert.NilError(t, err)
			if tt.wantValue != nil {
				assert.Equal(t, val.Value(), tt.wantValue)
			} else {
				assert.Equal(t, ref.Val(val), val)
			}
		})
	}
}
