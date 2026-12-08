/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"os"
	"regexp"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/pkg/centaurtest"
)

// TestCentaurVersionInSync keeps the README panel and the e2e api-rs image on envtest's Centaur version.
func TestCentaurVersionInSync(t *testing.T) {
	for file, re := range map[string]*regexp.Regexp{
		"../../README.md": regexp.MustCompile(`Tested against Centaur \[(v[0-9.]+)\]`),
		"../../test/e2e/centaur/kustomization.yaml": regexp.MustCompile(`newTag: (\S+)`),
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m := re.FindSubmatch(b)
		if m == nil || string(m[1]) != centaurtest.CentaurVersion {
			t.Errorf("%s does not name Centaur %s (the provider module's pkg/centaurtest pin): run task update-centaur VERSION=%s",
				file, centaurtest.CentaurVersion, centaurtest.CentaurVersion)
		}
	}
}
