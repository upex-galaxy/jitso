package cli

import "testing"

func TestHomeIsHOMEElseUSERPROFILE(t *testing.T) {
	for _, tt := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"HOME": "/h", "USERPROFILE": "/u"}, "/h"},
		{map[string]string{"USERPROFILE": "/u"}, "/u"},
		{map[string]string{"HOME": "", "USERPROFILE": "/u"}, "/u"},
		{map[string]string{}, ""},
	} {
		c := &Context{Sys: System{LookupEnv: func(k string) (string, bool) { v, ok := tt.env[k]; return v, ok }}}
		if got := c.Home(); got != tt.want {
			t.Errorf("%v: got %q, want %q", tt.env, got, tt.want)
		}
	}
}
