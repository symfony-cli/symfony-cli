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

package envs

import (
	"os"
	"path/filepath"

	. "gopkg.in/check.v1"
)

func (s *DockerSuite) TestComposeProjectNameFromComposeFiles(c *C) {
	for _, name := range []string{"COMPOSE_PROJECT_NAME", "COMPOSE_FILE"} {
		if value, ok := os.LookupEnv(name); ok {
			defer os.Setenv(name, value)
		}
		os.Unsetenv(name)
	}

	for name, tc := range map[string]struct {
		files    map[string]string
		expected string
	}{
		"name in compose file": {
			files: map[string]string{
				"compose.yaml": `name: my-app
x-healthcheck: &healthcheck
    interval: 10s
services:
    database:
        image: postgres:${POSTGRES_VERSION:-16}-alpine
        healthcheck:
            <<: *healthcheck
            test: ["CMD", "pg_isready"]
        ports:
            - "5432"
volumes:
    database_data:
`,
			},
			expected: "my-app",
		},
		"override file wins": {
			files: map[string]string{
				"docker-compose.yml":          "name: base\nservices: {}\n",
				"docker-compose.override.yml": "name: override\nservices:\n    mailer:\n        image: axllent/mailpit\n",
			},
			expected: "override",
		},
		"numeric name": {
			files:    map[string]string{"docker-compose.yml": "name: 2024\n"},
			expected: "2024",
		},
		"duplicate keys, last one wins": {
			files:    map[string]string{"compose.yaml": "name: first\nname: second\n"},
			expected: "second",
		},
		"invalid file falls back to the directory name": {
			files:    map[string]string{"compose.yaml": "name: [\n"},
			expected: "project",
		},
	} {
		dir := filepath.Join(c.MkDir(), "project")
		c.Assert(os.MkdirAll(dir, 0755), IsNil)
		for file, content := range tc.files {
			c.Assert(os.WriteFile(filepath.Join(dir, file), []byte(content), 0644), IsNil)
		}

		l := &Local{Dir: dir}
		c.Check(l.getComposeProjectName(), Equals, tc.expected, Commentf(name))
	}
}
