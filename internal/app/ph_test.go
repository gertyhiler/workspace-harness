package app

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPH(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("Go needed to build synthetic PH")
	}
	root := fixture(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "ph")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	source := filepath.Join(dir, "fake.go")
	write(t, source, `package main
import ("fmt";"os";"path/filepath")
func main(){
 a:=os.Args
 if len(a)!=5 || a[1]!="inspect" || !filepath.IsAbs(a[2]) || a[3]!="--format" || a[4]!="json"{os.Exit(2)}
 if filepath.Base(a[2])=="billing"{os.Exit(1)}
 fmt.Print("{\"schema\":1,\"audit\":[{\"state\":\"custom\"}],\"extra\":true}")
}`)
	if out, err := exec.Command("go", "build", "-o", bin, source).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	t.Setenv("PATH", t.TempDir())
	if r := run(t, root, 1, "ph"); !strings.Contains(r.Warnings[0], "install") {
		t.Fatal(r)
	}
	run(t, root, 2, "ph", "--apply")
	run(t, root, 2, "ph", "all", "web")
	run(t, root, 3, "ph", "absent")
	t.Setenv("PATH", dir)
	r := run(t, root, 0, "ph", "site", "--json")
	if len(r.Items) != 1 || r.Items[0]["id"] != "web" || r.Items[0]["counts"].(map[string]int)["custom"] != 1 {
		t.Fatal(r)
	}
	payload, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(payload), `"extra":true`) {
		t.Fatal(string(payload), err)
	}
	for _, r := range []Result{run(t, root, 1, "ph"), run(t, dir, 1, "ph", "all")} {
		if r.Status != "partial" || len(r.Items) != len(run(t, root, 0, "projects").Items) {
			t.Fatal(r)
		}
		var out strings.Builder
		printPH(&out, r.Items)
		if !strings.Contains(out.String(), "exit status 1") || !strings.Contains(out.String(), "custom") || strings.Contains(out.String(), "extra") {
			t.Fatal(out.String())
		}
		for _, i := range r.Items {
			if i["workspace"] != "studio" || (i["id"] == "billing") != (i["error"] != nil) {
				t.Fatal(i)
			}
		}
	}
}
func TestPHInvalidReport(t *testing.T) {
	for _, input := range []string{"!", `{"schema":2,"audit":[]}`, `{"schema":1}`, `{"schema":1,"audit":[{}]}`} {
		if _, err := phCounts([]byte(input)); err == nil {
			t.Fatal(input)
		}
	}
}
