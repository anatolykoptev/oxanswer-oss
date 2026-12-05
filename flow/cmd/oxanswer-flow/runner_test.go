package main

import (
	"reflect"
	"testing"
)

func TestBuildCommands(t *testing.T) {
	py := func(rest ...string) []string {
		return append([]string{"uv", "run", "python", "-m"}, rest...)
	}
	cases := []struct {
		name    string
		args    map[string]any
		want    [][]string
		wantErr bool
	}{
		{"measure", map[string]any{"run_id": "r1"}, [][]string{py("oxanswer.measure", "run", "r1")}, false},
		{"diagnose", map[string]any{"run_id": "r1"}, [][]string{py("oxanswer.diagnose", "r1")}, false},
		{"fix", map[string]any{"run_id": "r1"}, [][]string{py("oxanswer.fix", "r1")}, false},
		{"apply", map[string]any{"run_id": "r1", "actions": []any{"act-01", "act-03"}},
			[][]string{py("oxanswer.fix", "apply", "r1", "act-01"), py("oxanswer.fix", "apply", "r1", "act-03")}, false},
		{"apply", map[string]any{"run_id": "r1", "actions": "$steps.approve.actions"}, nil, false},
		{"apply", map[string]any{"run_id": "r1", "actions": []any{"a; rm -rf /"}}, nil, true},
		{"measure", map[string]any{"run_id": "../x"}, nil, true},
		{"bogus", map[string]any{"run_id": "r1"}, nil, true},
	}
	for _, c := range cases {
		got, err := BuildCommands(c.name, c.args)
		if (err != nil) != c.wantErr || (!c.wantErr && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("%s %v: got %v err %v want %v", c.name, c.args, got, err, c.want)
		}
	}
}
