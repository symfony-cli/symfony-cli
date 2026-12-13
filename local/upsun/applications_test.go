/*
 * Copyright (c) 2026-present Fabien Potencier <fabien@symfony.com>
 *
 * This file is part of Symfony CLI project
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as
 * published by the Free Software Foundation, either version 3 of the
 * License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <http://www.gnu.org/licenses/>.
 */

package upsun

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type expectedApplication struct {
	name, typ, definitionFile, localRootDir string
	workers                                 []string
}

func assertApplications(t *testing.T, dir string, apps LocalApplications, expected []expectedApplication) {
	t.Helper()
	if len(apps) != len(expected) {
		t.Fatalf("got %d applications (%+v), expected %d", len(apps), apps, len(expected))
	}
	for i, e := range expected {
		app := apps[i]
		if app.Name != e.name || app.Type != e.typ {
			t.Errorf("application #%d: got %s (%s), expected %s (%s)", i, app.Name, app.Type, e.name, e.typ)
		}
		if app.DefinitionFile != filepath.Join(dir, e.definitionFile) {
			t.Errorf("application %s: got definition file %s, expected %s", e.name, app.DefinitionFile, e.definitionFile)
		}
		if app.LocalRootDir != filepath.Join(dir, e.localRootDir) {
			t.Errorf("application %s: got root dir %s, expected %s", e.name, app.LocalRootDir, e.localRootDir)
		}
		if len(app.Workers) != len(e.workers) {
			t.Errorf("application %s: got workers %v, expected %v", e.name, app.Workers, e.workers)
		}
		for _, worker := range e.workers {
			if _, ok := app.Workers[worker]; !ok {
				t.Errorf("application %s: missing worker %s in %v", e.name, worker, app.Workers)
			}
		}
	}
}

func TestFindLocalApplicationsUpsun(t *testing.T) {
	dir := writeTestFiles(t, map[string]string{
		".upsun/config.yaml": `x-php: &php
    type: "php:8.3"
    runtime:
        extensions: [apcu, ctype, iconv, mbstring, pdo_pgsql, sodium, xsl]

applications:
    app:
        <<: *php
        source:
            root: "/"
        variables:
            php:
                opcache.preload: config/preload.php
                assert.active: off
        web:
            locations:
                "/":
                    root: "public"
                    expires: 1h
                    passthru: "/index.php"
        mounts:
            "/var": { source: storage, source_path: var }
        hooks:
            build: |
                set -x -e
                curl -fs https://get.symfony.com/cloud/configurator | bash
                symfony-build
        workers:
            messenger:
                commands:
                    start: symfony console messenger:consume -vv --time-limit=3600 async
            scheduler: ~
    front:
        source:
            root: front
        type: nodejs:22

services:
    database:
        type: postgresql:16

routes:
    "https://{all}/": { type: upstream, upstream: "app:http" }
    "http://{all}/": { type: redirect, to: "https://{all}/" }
`,
		".upsun/workers.yaml": "applications:\n    api:\n        type: php:8.2\n        source:\n            root: api\n    api:\n        type: php:8.4\n        source:\n            root: api\n",
		".upsun/empty.yaml":   "# nothing yet\n",
	})

	assertApplications(t, dir, FindLocalApplications(dir), []expectedApplication{
		{name: "api", typ: "php:8.4", definitionFile: ".upsun/workers.yaml", localRootDir: "api"},
		{name: "app", typ: "php:8.3", definitionFile: ".upsun/config.yaml", localRootDir: "", workers: []string{"messenger", "scheduler"}},
		{name: "front", typ: "nodejs:22", definitionFile: ".upsun/config.yaml", localRootDir: "front"},
	})
}

func TestFindLocalApplicationsPlatformsh(t *testing.T) {
	dir := writeTestFiles(t, map[string]string{
		".platform/services.yaml": "database:\n    type: mariadb:10.11\n    disk: 1024\n",
		".platform/routes.yaml":   "\"https://{all}/\": { type: upstream, upstream: \"app:http\" }\n",
		".platform/applications.yaml": `- name: api
  type: 'php:8.3'
  source:
      root: api
  disk: 512
- name: 2024
  type: nodejs:22
  source: { root: front }
`,
		".platform.app.yaml": `name: app
type: php:8.3
relationships:
    database: "database:mysql"
disk: 512
build:
    flavor: none
workers:
    messenger:
        commands:
            start: symfony console messenger:consume async
`,
	})

	assertApplications(t, dir, FindLocalApplications(dir), []expectedApplication{
		{name: "2024", typ: "nodejs:22", definitionFile: ".platform/applications.yaml", localRootDir: "front"},
		{name: "api", typ: "php:8.3", definitionFile: ".platform/applications.yaml", localRootDir: "api"},
		{name: "app", typ: "php:8.3", definitionFile: ".platform.app.yaml", localRootDir: "", workers: []string{"messenger"}},
	})
}

func TestGetProjectIDFromConfigFile(t *testing.T) {
	for name, tc := range map[string]struct {
		content  string
		expected string
	}{
		"string":  {content: "id: abcdefgh1234\nhost: eu-5.platform.sh\n", expected: "abcdefgh1234"},
		"numeric": {content: "id: 123456789012\n", expected: "123456789012"},
		"empty":   {content: "", expected: ""},
		"invalid": {content: "id: [\n", expected: ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTestFiles(t, map[string]string{".upsun/local/project.yaml": tc.content})
			if id := getProjectIDFromConfigFile(Flex, dir, false); id != tc.expected {
				t.Errorf("got %q, expected %q", id, tc.expected)
			}
		})
	}
}
