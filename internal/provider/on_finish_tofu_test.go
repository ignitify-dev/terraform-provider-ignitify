// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const (
	configNoCallback   = "schema_version: 1\nslug: report\nruntime: python\n"
	configWithOnFinish = configNoCallback + "on_finish:\n  url: https://declared.example.test/done\n  secret: CALLBACK_SECRET\n"
	ownNotifyURL       = "https://hooks.example.test/done"
)

// TestTofuOnFinishAgainstFakeAPI runs real plans and applies on a task whose
// config declares its callback (`on_finish`). The file owns that callback: with
// no notify_url nothing changes after an apply, a move between the two owners
// works both ways, and both at once is an error that names the file. The
// testing library fails a step whose next plan is not empty.
func TestTofuOnFinishAgainstFakeAPI(t *testing.T) {
	if os.Getenv(envTerraformPath) == "" {
		t.Skipf("%s is not set; run `make test-tofu`", envTerraformPath)
	}
	notify := fmt.Sprintf(`
  notify_url               = %q
  notify_secret_wo         = %q
  notify_secret_wo_version = 1`, ownNotifyURL, fakeNotifySecret)
	refused := regexp.MustCompile(`declared in task\.yaml`)
	type step struct {
		file, notify string
		wantErr      *regexp.Regexp
		wantDrift    bool
	}
	cases := []struct {
		name        string
		steps       []step
		wantWarning bool
	}{
		{name: "declared, applied twice", steps: []step{{file: configWithOnFinish}, {file: configWithOnFinish}}},
		{name: "declared later", steps: []step{{file: configNoCallback}, {file: configWithOnFinish}, {file: configNoCallback}}},
		{name: "notify_url moves into the file", steps: []step{{file: configNoCallback, notify: notify}, {file: configWithOnFinish}}},
		{name: "on_finish moves to notify_url", steps: []step{{file: configWithOnFinish}, {file: configNoCallback, notify: notify}}},
		{name: "both on an update", steps: []step{{file: configNoCallback, notify: notify}, {file: configWithOnFinish, notify: notify, wantErr: refused}}},
		{name: "both on a create", wantWarning: true, steps: []step{
			{file: configWithOnFinish, notify: notify, wantDrift: true},
			{file: configWithOnFinish, notify: notify, wantErr: refused},
			{file: configWithOnFinish},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake, _ := newFakeAPI(t)
			warnings := &warningLog{}
			dir := t.TempDir()
			writeTaskFolder(t, dir, "report", "def run(p, c):\n    return 1\n")
			steps := make([]resource.TestStep, 0, len(tc.steps))
			for _, s := range tc.steps {
				steps = append(steps, resource.TestStep{
					PreConfig: func() {
						if err := os.WriteFile(filepath.Join(dir, fakeConfig), []byte(s.file), 0o644); err != nil {
							t.Fatal(err)
						}
					},
					Config: fmt.Sprintf(`
provider "ignitify" {
  endpoint = %q
  api_key  = "fake-test-key"
}

resource "ignitify_task" "t" {
  slug = "report"
}

resource "ignitify_deployment" "d" {
  task       = ignitify_task.t.slug
  source_dir = %q%s
}
`, fake.baseURL, dir, s.notify),
					ExpectError:        s.wantErr,
					ExpectNonEmptyPlan: s.wantDrift,
				})
			}
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: warnings.providers(), Steps: steps})
			if got := warnings.has(notifyNotSetSummary); got != tc.wantWarning {
				t.Errorf("%q warning: %v, want %v (all: %v)", notifyNotSetSummary, got, tc.wantWarning, warnings.all())
			}
		})
	}
}
