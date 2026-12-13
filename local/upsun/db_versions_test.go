/*
 * Copyright (c) 2024-present Fabien Potencier <fabien@symfony.com>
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

	"github.com/rs/zerolog"
	. "gopkg.in/check.v1"
)

func Test(t *testing.T) { TestingT(t) }

type PlatformSuite struct{}

var _ = Suite(&PlatformSuite{})

func (s *PlatformSuite) TestReadDBVersionFromDoctrineConfigYAML(c *C) {
	version, err := ReadDBVersionFromDoctrineConfigYAML("testdata/projectA")
	c.Assert(err, IsNil)
	c.Assert(version, Equals, "")
}

func (s *PlatformSuite) TestReadDBVersionFromDoctrineConfigYAMLConnections(c *C) {
	for name, tc := range map[string]struct {
		config   string
		expected string
	}{
		"top-level server version": {
			config:   "doctrine:\n    dbal:\n        server_version: '16'\n",
			expected: "16",
		},
		"implicit default connection": {
			config:   "doctrine:\n    dbal:\n        connections:\n            default:\n                server_version: '15'\n",
			expected: "15",
		},
		"custom default connection": {
			config:   "doctrine:\n    dbal:\n        default_connection: main\n        connections:\n            main:\n                server_version: '10.1'\n            legacy:\n                server_version: '5.7'\n",
			expected: "10.1",
		},
		"unquoted integer version": {
			config:   "doctrine:\n    dbal:\n        server_version: 16\n",
			expected: "16",
		},
		"unquoted float versions keep their trailing zeros": {
			config:   "doctrine:\n    dbal:\n        default_connection: main\n        connections:\n            main:\n                server_version: 8.0\n            legacy:\n                server_version: 5.7\n",
			expected: "8.0",
		},
		"Symfony tags and environment sections": {
			config: `doctrine:
    dbal:
        url: '%env(resolve:DATABASE_URL)%'
        server_version: '16'
        types:
            uuid: !php/const Symfony\Bridge\Doctrine\Types\UuidType::NAME
        profiling_collect_backtrace: '%kernel.debug%'
        use_savepoints: true
    orm:
        auto_generate_proxy_classes: true
        mappings:
            App:
                type: attribute
                is_bundle: false
                dir: '%kernel.project_dir%/src/Entity'
                prefix: 'App\Entity'

when@test:
    doctrine:
        dbal:
            dbname_suffix: '_test%env(default::TEST_TOKEN)%'

when@prod:
    doctrine:
        orm:
            auto_generate_proxy_classes: false
            query_cache_driver:
                type: pool
                pool: doctrine.system_cache_pool
`,
			expected: "16",
		},
		"tagged server version": {
			config:   "doctrine:\n    dbal:\n        server_version: !php/const App\\Kernel::DB_VERSION\n",
			expected: "App\\Kernel::DB_VERSION",
		},
		"duplicate keys, last one wins": {
			config:   "doctrine:\n    dbal:\n        server_version: '15'\n        server_version: '16'\n",
			expected: "16",
		},
		"empty file": {
			config:   "",
			expected: "",
		},
		"custom default connection without version": {
			config:   "doctrine:\n    dbal:\n        server_version: '14'\n        default_connection: main\n        connections:\n            main:\n                url: '%env(DATABASE_URL)%'\n",
			expected: "14",
		},
	} {
		dir := c.MkDir()
		c.Assert(os.MkdirAll(filepath.Join(dir, "config", "packages"), 0755), IsNil)
		c.Assert(os.WriteFile(filepath.Join(dir, "config", "packages", "doctrine.yaml"), []byte(tc.config), 0644), IsNil)

		version, err := ReadDBVersionFromDoctrineConfigYAML(dir)
		c.Assert(err, IsNil, Commentf(name))
		c.Assert(version, Equals, tc.expected, Commentf(name))
	}
}

func (s *PlatformSuite) TestReadDBVersionFromPlatformServiceYAML(c *C) {
	for name, tc := range map[string]struct {
		files        map[string]string
		expectedFile string
		expectedName string
		expectedVer  string
	}{
		"Platform.sh services": {
			files: map[string]string{
				".platform/services.yaml": "# The services of the project.\ndatabase:\n    type: \"mariadb:10.11\"\n    disk: 2048\n    configuration:\n        schemas: [main]\n        endpoints:\n            main: { default_schema: main, privileges: { main: admin } }\n\ncache:\n    type: redis:7.2\n",
			},
			expectedFile: filepath.Join(".platform", "services.yaml"),
			expectedName: "mariadb",
			expectedVer:  "10.11",
		},
		"Platform.sh duplicate services, last one wins": {
			files: map[string]string{
				".platform/services.yaml": "database:\n    type: postgresql:15\ndatabase:\n    type: postgresql:16\n",
			},
			expectedFile: filepath.Join(".platform", "services.yaml"),
			expectedName: "postgresql",
			expectedVer:  "16",
		},
		"Upsun services": {
			files: map[string]string{
				".upsun/services.yaml": "x-disk: &disk\n    disk: 1024\nservices:\n    database:\n        <<: *disk\n        type: postgresql:16\n    cache:\n        type: valkey:8.0\nroutes:\n    \"https://{all}/\": { type: upstream, upstream: \"app:http\" }\n",
			},
			expectedFile: filepath.Join(".upsun", "services.yaml"),
			expectedName: "postgresql",
			expectedVer:  "16",
		},
	} {
		dir := c.MkDir()
		for file, content := range tc.files {
			c.Assert(os.MkdirAll(filepath.Join(dir, filepath.Dir(file)), 0755), IsNil)
			c.Assert(os.WriteFile(filepath.Join(dir, file), []byte(content), 0644), IsNil)
		}

		file, dbName, dbVersion := ReadDBVersionFromPlatformServiceYAML(dir, zerolog.Nop())
		c.Assert(file, Equals, tc.expectedFile, Commentf(name))
		c.Assert(dbName, Equals, tc.expectedName, Commentf(name))
		c.Assert(dbVersion, Equals, tc.expectedVer, Commentf(name))
	}
}
