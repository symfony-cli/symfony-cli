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

package envs

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/moby/moby/api/types/container"
	docker "github.com/moby/moby/client"
	"github.com/rs/zerolog"
	"github.com/symfony-cli/terminal"
	. "gopkg.in/check.v1"
)

type DockerSuite struct{}

var _ = Suite(&DockerSuite{})

func (s *DockerSuite) TestNormalizeDockerComposeProjectName(c *C) {
	for _, testCase := range []struct {
		ProjectName, Expected, ExpectedLegacy string
	}{
		{"foo", "foo", "foo"},
		{"simple-composefile", "simple-composefile", "simplecomposefile"},
		{"multiple-compose-files", "multiple-compose-files", "multiplecomposefiles"},
		{"MyProject", "myproject", "myproject"},
		{"MyProject2", "myproject2", "myproject2"},
		{"symfony.com", "symfonycom", "symfonycom"},
		{"oss-websites", "oss-websites", "osswebsites"},
		{"symfony-dev", "symfony-dev", "symfonydev"},
	} {
		c.Check(normalizeDockerComposeProjectName(testCase.ProjectName), Equals, testCase.Expected)
		c.Check(normalizeDockerComposeProjectNameLegacy(testCase.ProjectName), Equals, testCase.ExpectedLegacy)
	}
}

func (s *DockerSuite) TestSortedPortsPreferTCP(c *C) {
	ports := sortedPorts{
		{PrivatePort: 443, PublicPort: 30001, Type: "udp"},
		{PrivatePort: 443, PublicPort: 30002, Type: "tcp"},
		{PrivatePort: 80, PublicPort: 30003, Type: "tcp"},
	}
	sort.Sort(ports)

	c.Check(ports[0].PublicPort, Equals, uint16(30003))
	c.Check(ports[1].PublicPort, Equals, uint16(30002))

	_, _, port := mercureEndpoint("localhost", ports)
	c.Check(port.PublicPort, Equals, uint16(30002))
}

func (s *DockerSuite) TestMercureEndpoint(c *C) {
	ports := func(privatePorts ...uint16) []container.PortSummary {
		var ps []container.PortSummary
		for _, p := range privatePorts {
			ps = append(ps, container.PortSummary{PrivatePort: p, PublicPort: 30000 + p})
		}
		return ps
	}

	for _, tc := range []struct {
		serverName       string
		ports            []container.PortSummary
		expectedScheme   string
		expectedHostname string
		expectedPort     uint16
	}{
		// default SERVER_NAME (localhost) serves HTTPS on 443
		{"", ports(80, 443), "https", "localhost", 30443},
		// HTTPS port not published, fall back to the first one
		{"", ports(80), "http", "", 30080},
		{":80", ports(80), "http", "", 30080},
		{":9877", ports(9877), "http", "", 39877},
		{"mercure.superproject.localhost:80", ports(80), "http", "mercure.superproject.localhost", 30080},
		{"mercure.localhost", ports(80, 443), "https", "mercure.localhost", 30443},
		{"mercure.localhost:8443", ports(8443), "https", "mercure.localhost", 38443},
		{"http://mercure.localhost:8080", ports(8080), "http", "mercure.localhost", 38080},
		{"https://:8443", ports(8443), "https", "", 38443},
		{"*.example.com:80", ports(80), "http", "", 30080},
		// first address with a published port wins
		{"localhost, :80", ports(80), "http", "", 30080},
		{"localhost :80", ports(80, 443), "https", "localhost", 30443},
		// nothing matches, fall back to HTTP on the first published port
		{"", ports(9877), "http", "", 39877},
	} {
		scheme, hostname, port := mercureEndpoint(tc.serverName, tc.ports)
		comment := Commentf("SERVER_NAME=%q", tc.serverName)
		c.Check(scheme, Equals, tc.expectedScheme, comment)
		c.Check(hostname, Equals, tc.expectedHostname, comment)
		c.Check(port.PublicPort, Equals, tc.expectedPort, comment)
	}
}

func setEnv(c *C, key, value string) func() {
	old, ok := os.LookupEnv(key)
	c.Assert(os.Setenv(key, value), IsNil)
	return func() {
		if ok {
			os.Setenv(key, old)
		} else {
			os.Unsetenv(key)
		}
	}
}

func (s *DockerSuite) TestDockerDesktopHost(c *C) {
	home := c.MkDir()
	defer setEnv(c, "HOME", home)()
	defer setEnv(c, "USERPROFILE", home)()
	defer setEnv(c, "DOCKER_HOST", "")()

	host, err := dockerDesktopHost()
	c.Assert(err, IsNil)
	c.Check(host, Equals, "")

	socket := filepath.Join(home, ".docker", "run", "docker.sock")
	c.Assert(os.MkdirAll(filepath.Dir(socket), 0o755), IsNil)
	c.Assert(os.WriteFile(socket, nil, 0o600), IsNil)

	for dockerHost, expected := range map[string]string{
		"":                        "unix://" + socket,
		docker.DefaultDockerHost:  "unix://" + socket,
		"tcp://127.0.0.1:2375":    "",
		"unix:///tmp/docker.sock": "",
	} {
		os.Setenv("DOCKER_HOST", dockerHost)
		host, err := dockerDesktopHost()
		c.Assert(err, IsNil)
		c.Check(host, Equals, expected, Commentf("DOCKER_HOST=%q", dockerHost))
	}
}

type fakeDockerContainer struct {
	summary container.Summary
	env     []string
}

func newFakeDockerDaemon(c *C, containers []fakeDockerContainer) (*httptest.Server, *[]string) {
	var userAgents []string
	versionPrefix := regexp.MustCompile(`^/v[0-9.]+`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgents = append(userAgents, r.UserAgent())
		path := versionPrefix.ReplaceAllString(r.URL.Path, "")
		w.Header().Set("Api-Version", "1.47")
		if path == "/_ping" {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if path == "/containers/json" {
			var summaries []container.Summary
			for _, container := range containers {
				summaries = append(summaries, container.summary)
			}
			c.Check(json.NewEncoder(w).Encode(summaries), IsNil)
			return
		}
		for _, container := range containers {
			if path == "/containers/"+container.summary.ID+"/json" {
				c.Check(json.NewEncoder(w).Encode(map[string]interface{}{
					"Id":     container.summary.ID,
					"Config": map[string]interface{}{"Env": container.env},
				}), IsNil)
				return
			}
		}
		http.NotFound(w, r)
	}))
	return server, &userAgents
}

func (s *DockerSuite) TestRelationshipsFromDocker(c *C) {
	port := func(private, public uint16, typ string) container.PortSummary {
		return container.PortSummary{PrivatePort: private, PublicPort: public, Type: typ}
	}
	labels := func(project, service string, extra ...string) map[string]string {
		l := map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service}
		for i := 0; i < len(extra); i += 2 {
			l[extra[i]] = extra[i+1]
		}
		return l
	}
	server, userAgents := newFakeDockerDaemon(c, []fakeDockerContainer{
		{
			summary: container.Summary{ID: "db", Names: []string{"/db"}, Image: "postgres:16-alpine", Labels: labels("my-project", "database"), Ports: []container.PortSummary{port(5432, 32768, "tcp"), port(5432, 32768, "tcp")}},
			env:     []string{"POSTGRES_USER=app", "POSTGRES_PASSWORD=!ChangeMe!", "POSTGRES_DB=app", "PG_VERSION=16.4"},
		},
		{
			summary: container.Summary{ID: "redis", Names: []string{"/redis"}, Image: "redis", Labels: labels("myproject", "redis", "com.symfony.server.service-prefix", "cache"), Ports: []container.PortSummary{port(6379, 32769, "tcp")}},
		},
		{
			summary: container.Summary{ID: "mailer", Names: []string{"/mailer"}, Image: "axllent/mailpit", Labels: labels("my-project", "mailer"), Ports: []container.PortSummary{port(8025, 32771, "tcp"), port(1025, 32770, "tcp")}},
		},
		{
			summary: container.Summary{ID: "mercure", Names: []string{"/mercure"}, Image: "dunglas/mercure", Labels: labels("my-project", "mercure"), Ports: []container.PortSummary{port(443, 32773, "udp"), port(443, 32773, "tcp"), port(80, 32772, "tcp")}},
			env:     []string{"SERVER_NAME=:80"},
		},
		{
			summary: container.Summary{ID: "web", Names: []string{"/web"}, Image: "nginx", Labels: labels("my-project", "web"), Ports: []container.PortSummary{port(443, 32774, "udp"), port(443, 32775, "tcp")}},
		},
		{
			summary: container.Summary{ID: "ignored", Names: []string{"/ignored"}, Image: "redis", Labels: labels("my-project", "ignored", "com.symfony.server.service-ignore", "true"), Ports: []container.PortSummary{port(6379, 32776, "tcp")}},
		},
		{
			summary: container.Summary{ID: "unpublished", Names: []string{"/unpublished"}, Image: "redis", Labels: labels("my-project", "unpublished"), Ports: []container.PortSummary{port(6379, 0, "tcp")}},
		},
		{
			summary: container.Summary{ID: "other", Names: []string{"/other"}, Image: "redis", Labels: labels("other-project", "redis"), Ports: []container.PortSummary{port(6379, 32777, "tcp")}},
		},
		{
			summary: container.Summary{ID: "standalone", Names: []string{"/standalone"}, Image: "redis", Ports: []container.PortSummary{port(6379, 32778, "tcp")}},
		},
	})
	defer server.Close()
	defer setEnv(c, "DOCKER_HOST", "tcp://"+server.Listener.Addr().String())()
	defer setEnv(c, "COMPOSE_PROJECT_NAME", "My-Project")()

	l := &Local{Dir: c.MkDir()}
	rels := l.RelationshipsFromDocker()

	endpoint := func(rel, scheme, port string) map[string]interface{} {
		return map[string]interface{}{"host": "127.0.0.1", "ip": "127.0.0.1", "port": port, "rel": rel, "scheme": scheme}
	}
	c.Check(rels, DeepEquals, Relationships{
		"database": {{
			"host":     "127.0.0.1",
			"ip":       "127.0.0.1",
			"username": "app",
			"password": "!ChangeMe!",
			"path":     "app",
			"version":  "16.4",
			"port":     "32768",
			"query":    map[string]bool{"is_master": true},
			"rel":      "pgsql",
			"scheme":   "pgsql",
		}},
		"cache":      {endpoint("redis", "redis", "32769")},
		"mailer":     {endpoint("mailer", "smtp", "32770")},
		"mailer-web": {endpoint("mailer", "http", "32771")},
		"mercure":    {endpoint("mercure", "http", "32772")},
		"web":        {endpoint("simple", "https", "32775")},
	})
	c.Check(l.DockerEnv, Equals, true)
	c.Assert(*userAgents, Not(HasLen), 0)
	for _, ua := range *userAgents {
		c.Check(ua, Equals, dockerUserAgent)
	}
}

func (s *DockerSuite) TestRelationshipsFromDockerWithoutDaemon(c *C) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	c.Assert(err, IsNil)
	address := listener.Addr().String()
	c.Assert(listener.Close(), IsNil)

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message": "boom"}`, http.StatusInternalServerError)
	}))
	defer failing.Close()

	defer setEnv(c, "COMPOSE_PROJECT_NAME", "my-project")()
	defer setEnv(c, "DOCKER_HOST", "")()
	logger := terminal.Logger
	defer func() { terminal.Logger = logger }()

	for dockerHost, expectedWarning := range map[string]bool{
		"tcp://" + address:                          true,
		"tcp://" + failing.Listener.Addr().String(): false,
	} {
		var logs bytes.Buffer
		terminal.Logger = zerolog.New(&logs)
		os.Setenv("DOCKER_HOST", dockerHost)

		l := &Local{Dir: c.MkDir()}
		c.Check(l.RelationshipsFromDocker(), IsNil)
		c.Check(l.DockerEnv, Equals, false)
		c.Check(bytes.Contains(logs.Bytes(), []byte(`"level":"warn"`)), Equals, expectedWarning, Commentf("DOCKER_HOST=%q: %s", dockerHost, logs.String()))
	}
}
