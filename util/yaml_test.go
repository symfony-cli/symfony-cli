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

package util

import (
	"reflect"
	"testing"
)

type yamlTestConfig struct {
	Daemon  *bool             `yaml:"daemon"`
	Port    int               `yaml:"port"`
	Version string            `yaml:"version"`
	Names   []string          `yaml:"names"`
	Workers map[string]string `yaml:"workers"`
}

func TestUnmarshalYAML(t *testing.T) {
	yes, no := true, false
	for name, tc := range map[string]struct {
		input    string
		expected yamlTestConfig
	}{
		"empty input":                   {input: ""},
		"comment only":                  {input: "# nothing here\n"},
		"document start only":           {input: "---\n"},
		"unknown fields are ignored":    {input: "unknown: 1\nport: 8000\n", expected: yamlTestConfig{Port: 8000}},
		"duplicate field (last wins)":   {input: "port: 8000\nport: 9000\n", expected: yamlTestConfig{Port: 9000}},
		"duplicate map key (last wins)": {input: "workers:\n    a: x\n    a: y\n", expected: yamlTestConfig{Workers: map[string]string{"a": "y"}}},
		"only the first document is read": {
			input:    "port: 8000\n---\nport: 9000\n---\n: : invalid\n",
			expected: yamlTestConfig{Port: 8000},
		},
		"YAML 1.1 true booleans":  {input: "daemon: yes\n", expected: yamlTestConfig{Daemon: &yes}},
		"YAML 1.1 on boolean":     {input: "daemon: On\n", expected: yamlTestConfig{Daemon: &yes}},
		"YAML 1.1 y boolean":      {input: "daemon: y\n", expected: yamlTestConfig{Daemon: &yes}},
		"YAML 1.1 false booleans": {input: "daemon: NO\n", expected: yamlTestConfig{Daemon: &no}},
		"YAML 1.1 off boolean":    {input: "daemon: off\n", expected: yamlTestConfig{Daemon: &no}},
		"YAML 1.1 n boolean":      {input: "daemon: n\n", expected: yamlTestConfig{Daemon: &no}},
		"null boolean":            {input: "daemon: ~\n"},
		"legacy octal integer":    {input: "port: 0755\n", expected: yamlTestConfig{Port: 0755}},
		"YAML 1.2 octal integer":  {input: "port: 0o755\n", expected: yamlTestConfig{Port: 0755}},
		"hexadecimal integer":     {input: "port: 0x1F40\n", expected: yamlTestConfig{Port: 8000}},
		"underscored integer":     {input: "port: 8_000\n", expected: yamlTestConfig{Port: 8000}},
		"scalars into strings are kept verbatim": {
			input:    "version: 8.0\nnames: [yes, on, 0123, 0x10, 1.50, 1e3, 10.10]\n",
			expected: yamlTestConfig{Version: "8.0", Names: []string{"yes", "on", "0123", "0x10", "1.50", "1e3", "10.10"}},
		},
		"boolean-like map keys are kept verbatim": {
			input:    "workers:\n    yes: a\n    on: b\n    1.0: c\n",
			expected: yamlTestConfig{Workers: map[string]string{"yes": "a", "on": "b", "1.0": "c"}},
		},
		"custom tags are ignored for strings": {
			input:    "version: !php/const App\\Kernel::VERSION\n",
			expected: yamlTestConfig{Version: "App\\Kernel::VERSION"},
		},
		"merge keys": {
			input:    "base: &base\n    port: 8000\n    version: '16'\n<<: *base\nversion: '17'\n",
			expected: yamlTestConfig{Port: 8000, Version: "17"},
		},
		"byte order mark":      {input: "\ufeffport: 8000\n", expected: yamlTestConfig{Port: 8000}},
		"Windows line endings": {input: "port: 8000\r\nversion: '16'\r\n", expected: yamlTestConfig{Port: 8000, Version: "16"}},
	} {
		t.Run(name, func(t *testing.T) {
			var config yamlTestConfig
			if err := UnmarshalYAML([]byte(tc.input), &config); err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if !reflect.DeepEqual(config, tc.expected) {
				t.Errorf("got %+v, expected %+v", config, tc.expected)
			}
		})
	}
}

func TestUnmarshalYAMLErrors(t *testing.T) {
	for name, input := range map[string]string{
		"invalid syntax":           "port: [\n",
		"tab indentation":          "workers:\n\ta: b\n",
		"string into integer":      "port: '8000'\n",
		"string into slice":        "names: foo\n",
		"invalid boolean":          "daemon: tRUE\n",
		"out of range integer":     "port: 99999999999999999999\n",
		"non-mapping document":     "just a string\n",
		"sequence into a struct":   "[1, 2]\n",
		"invalid legacy octal int": "port: 08000x\n",
	} {
		t.Run(name, func(t *testing.T) {
			var config yamlTestConfig
			if err := UnmarshalYAML([]byte(input), &config); err == nil {
				t.Errorf("expected an error, got %+v", config)
			}
		})
	}
}
