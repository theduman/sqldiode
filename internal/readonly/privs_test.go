package readonly

import (
	"reflect"
	"testing"
)

func TestWritePrivileges(t *testing.T) {
	reader := []string{
		"GRANT USAGE ON *.* TO `r`@`%`",
		"GRANT SELECT, SHOW VIEW ON `shop`.* TO `r`@`%`",
		"GRANT SELECT (`id`, `name`) ON `shop`.`users` TO `r`@`%`",
	}
	if got := WritePrivileges(reader); len(got) != 0 {
		t.Errorf("reader flagged: %v", got)
	}
	writer := []string{
		"GRANT SELECT, INSERT, UPDATE ON `shop`.* TO `w`@`%`",
		"GRANT ALL PRIVILEGES ON `x`.* TO `w`@`%`",
		"GRANT `app_rw`@`%` TO `w`@`%`",
	}
	want := []string{"INSERT", "UPDATE", "ALL PRIVILEGES", "ROLE `app_rw`@`%`"}
	if got := WritePrivileges(writer); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestParseMajor(t *testing.T) {
	cases := map[string]int{"8.4.13": 8, "5.7.44-log": 5, "9.6.0": 9, "x": 0}
	for v, want := range cases {
		if got := parseMajor(v); got != want {
			t.Errorf("%s: %d", v, got)
		}
	}
}
