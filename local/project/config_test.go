/*
 * Copyright (c) 2021-present Fabien Potencier <fabien@symfony.com>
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

package project

import (
	"os"
	"path/filepath"

	"github.com/rs/zerolog"
	"github.com/symfony-cli/console"
	. "gopkg.in/check.v1"
)

type ConfigSuite struct{}

var _ = Suite(&ConfigSuite{})

func (s *ConfigSuite) TestDefaultConfig(c *C) {
	config, err := NewConfigFromDirectory(
		zerolog.Nop(),
		"",
		"",
	)
	c.Assert(err, IsNil)
	c.Assert(config, NotNil)
	c.Assert(config.LoadedFiles, HasLen, 0)
}

func (s *ConfigSuite) TestConfigFromDirectory(c *C) {
	config, err := NewConfigFromDirectory(
		zerolog.Nop(),
		"testdata",
		"testdata",
	)
	c.Assert(err, IsNil)
	c.Assert(config, NotNil)

	c.Assert(config.LoadedFiles, DeepEquals, []string{
		".symfony.local.dist.yaml",
		".symfony.local.yaml",
		".symfony.local.override.yaml",
	})

	c.Assert(config.NoWorkers, Equals, true)
	c.Assert(config.Daemon, Equals, false)

	c.Assert(config.Proxy.Domains, DeepEquals, []string{"foo"})
	c.Assert(config.Proxy.Domains, DeepEquals, []string{"foo"})

	c.Assert(config.HTTP.PreferredPort, Equals, 8181)
	c.Assert(config.HTTP.ProxyMercure, Equals, true)

	c.Assert(config.Workers, HasLen, 3)
	c.Assert(config.Workers["docker_compose"].Cmd, NotNil)
	c.Assert(config.Workers["docker_compose"].Cmd, Not(Equals), []string{})

	c.Assert(config.Workers["messenger_consume_async"].Cmd, NotNil)
	c.Assert(config.Workers["messenger_consume_async"].Cmd, Not(Equals), []string{})

	c.Assert(config.Workers["my_node_process"].Cmd, DeepEquals, []string{"npx", "foo"})
	c.Assert(config.Workers["my_node_process"].Watch, DeepEquals, []string{".node_version"})
}

func (s *ConfigSuite) TestConfigFromContext(c *C) {
	app := console.Application{
		Flags: ConfigurationFlags,
		Action: func(context *console.Context) error {
			config, err := NewConfigFromContext(
				context,
				zerolog.Nop(),
				"testdata",
				"testdata",
			)
			c.Assert(err, IsNil)
			c.Assert(config, NotNil)

			//c.Assert(config.HTTP.PreferredPort, Equals, 8282)
			c.Assert(config.HTTP.AllowHTTP, Equals, true)
			c.Assert(config.HTTP.ProxyMercure, Equals, false)

			c.Assert(config.NoWorkers, Equals, true)
			c.Assert(config.Daemon, Equals, false)

			c.Assert(config.Proxy.Domains, DeepEquals, []string{"foo"})
			c.Assert(config.Proxy.Domains, DeepEquals, []string{"foo"})

			c.Assert(config.Workers, HasLen, 3)
			c.Assert(config.Workers["docker_compose"].Cmd, NotNil)
			c.Assert(config.Workers["docker_compose"].Cmd, Not(Equals), []string{})

			c.Assert(config.Workers["messenger_consume_async"].Cmd, NotNil)
			c.Assert(config.Workers["messenger_consume_async"].Cmd, Not(Equals), []string{})

			c.Assert(config.Workers["my_node_process"].Cmd, DeepEquals, []string{"npx", "foo"})
			c.Assert(config.Workers["my_node_process"].Watch, DeepEquals, []string{".node_version"})

			return nil
		},
	}
	c.Check(app.Run([]string{"--port=8282", "--allow-http=true", "--proxy-mercure=false"}), IsNil)
}

func (s *ConfigSuite) TestListenIpFromContext(c *C) {
	for _, tc := range []struct {
		listenIp string
		expected string
	}{
		{"127.0.0.1", "127.0.0.1"},
		{"::1", "::1"},
		{"[::1]", "::1"},
		{"[::]", "::"},
	} {
		app := console.Application{
			Flags: ConfigurationFlags,
			Action: func(context *console.Context) error {
				config, err := NewConfigFromContext(context, zerolog.Nop(), "testdata", "testdata")
				c.Assert(err, IsNil)
				c.Check(config.HTTP.ListenIp, Equals, tc.expected, Commentf(tc.listenIp))
				return nil
			},
		}
		c.Check(app.Run([]string{"symfony", "--listen-ip=" + tc.listenIp}), IsNil)
	}
}

func (s *ConfigSuite) TestConfigFileYAMLCompatibility(c *C) {
	configFile := filepath.Join(c.MkDir(), ".symfony.local.yaml")
	c.Assert(os.WriteFile(configFile, []byte(`daemon: yes
no_workers: off
http:
    port: 8000
    port: 8001
    preferred_port: 0x1F41
    allow_http: on
    no_tls: n
    use_gzip: Y
    passthru: yes
    document_root: 0755
proxy:
    domains: [wildcard, on]
workers:
    docker_compose: ~
    messenger_consume_async: ~
    my_worker:
        cmd: [symfony, console, app:foo]
    my_worker:
        cmd: [symfony, console, app:bar]
        watch: [config, src]
`), 0644), IsNil)

	config, err := newConfigFromFile(configFile)
	c.Assert(err, IsNil)
	c.Assert(*config.Daemon, Equals, true)
	c.Assert(*config.NoWorkers, Equals, false)
	c.Assert(*config.HTTP.Port, Equals, 8001)
	c.Assert(*config.HTTP.PreferredPort, Equals, 8001)
	c.Assert(*config.HTTP.AllowHTTP, Equals, true)
	c.Assert(*config.HTTP.NoTLS, Equals, false)
	c.Assert(*config.HTTP.UseGzip, Equals, true)
	c.Assert(*config.HTTP.Passthru, Equals, "yes")
	c.Assert(*config.HTTP.DocumentRoot, Equals, "0755")
	c.Assert(config.HTTP.TlsKeyLogFile, IsNil)
	c.Assert(config.Proxy.Domains, DeepEquals, []string{"wildcard", "on"})
	c.Assert(config.Workers, HasLen, 3)
	c.Assert(config.Workers["docker_compose"].Cmd, DeepEquals, workerCommand{"docker", "compose", "up"})
	c.Assert(config.Workers["messenger_consume_async"].Cmd, DeepEquals, workerCommand{"symfony", "console", "messenger:consume", "async"})
	c.Assert(config.Workers["my_worker"].Cmd, DeepEquals, workerCommand{"symfony", "console", "app:bar"})
	c.Assert(config.Workers["my_worker"].Watch, DeepEquals, []string{"config", "src"})
}

func (s *ConfigSuite) TestWorkerCommandPreservesNullArguments(c *C) {
	dir := c.MkDir()
	c.Assert(os.WriteFile(filepath.Join(dir, ".symfony.local.yaml"), []byte(`empty: &empty null
workers:
    job:
        cmd: [/bin/sh, ./capture.sh, null, value, *empty, '', 'null', 8.0]
`), 0644), IsNil)

	config, err := NewConfigFromDirectory(zerolog.Nop(), dir, dir)
	c.Assert(err, IsNil)
	c.Assert(config.Workers["job"].Cmd, DeepEquals, []string{"/bin/sh", "./capture.sh", "", "value", "", "", "null", "8.0"})
}

func (s *ConfigSuite) TestHTTPConfigKeepsMergedDefaults(c *C) {
	dir := c.MkDir()
	c.Assert(os.WriteFile(filepath.Join(dir, ".symfony.local.yaml"), []byte(`defaults: &defaults
    http:
        document_root: public_html
        port: 8000
<<: *defaults
http:
    port: 8080
`), 0644), IsNil)

	config, err := NewConfigFromDirectory(zerolog.Nop(), dir, dir)
	c.Assert(err, IsNil)
	project, err := New(config, "test")
	c.Assert(err, IsNil)
	c.Assert(project.HTTP.DocumentRoot, Equals, filepath.Join(dir, "public_html")+string(os.PathSeparator))
	c.Assert(project.HTTP.Port, Equals, 8080)
}

func (s *ConfigSuite) TestHTTPConfigKeepsMergeSequencePrecedence(c *C) {
	dir := c.MkDir()
	c.Assert(os.WriteFile(filepath.Join(dir, ".symfony.local.yaml"), []byte(`preferred: &preferred
    http:
        port: 8080
fallback: &fallback
    http:
        document_root: public_html
        port: 8000
<<: [*preferred, *fallback]
`), 0644), IsNil)

	config, err := NewConfigFromDirectory(zerolog.Nop(), dir, dir)
	c.Assert(err, IsNil)
	c.Assert(config.HTTP.DocumentRoot, Equals, "public_html")
	c.Assert(config.HTTP.Port, Equals, 8080)
}

func (s *ConfigSuite) TestEmptyConfigFile(c *C) {
	configFile := filepath.Join(c.MkDir(), ".symfony.local.yaml")
	c.Assert(os.WriteFile(configFile, []byte("# nothing configured yet\n"), 0644), IsNil)

	config, err := newConfigFromFile(configFile)
	c.Assert(err, IsNil)
	c.Assert(config.Daemon, IsNil)
	c.Assert(config.HTTP, IsNil)
	c.Assert(config.Workers, IsNil)
}
