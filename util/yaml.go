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
	"bytes"
	"io"

	"github.com/pkg/errors"
	"go.yaml.in/yaml/v4"
)

// UnmarshalYAML decodes the first YAML document of in into out.
//
// Like gopkg.in/yaml.v2, it accepts empty input and duplicate mapping keys
// (the last occurrence wins) so that existing configuration files keep working.
func UnmarshalYAML(in []byte, out any, options ...yaml.Option) error {
	defaults := []yaml.Option{yaml.WithV3Defaults(), yaml.WithUniqueKeys(false), yaml.WithSingleDocument()}
	loader, err := yaml.NewLoader(bytes.NewReader(in), append(defaults, options...)...)
	if err != nil {
		return errors.WithStack(err)
	}
	if err := loader.Load(out); err != nil && !errors.Is(err, io.EOF) {
		return errors.WithStack(err)
	}
	return nil
}
