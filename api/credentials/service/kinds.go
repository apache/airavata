/**
*
* Licensed to the Apache Software Foundation (ASF) under one
* or more contributor license agreements. See the NOTICE file
* distributed with this work for additional information
* regarding copyright ownership. The ASF licenses this file
* to you under the Apache License, Version 2.0 (the
* "License"); you may not use this file except in compliance
* with the License. You may obtain a copy of the License at
*
* http://www.apache.org/licenses/LICENSE-2.0
*
* Unless required by applicable law or agreed to in writing,
* software distributed under the License is distributed on an
* "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
* KIND, either express or implied. See the License for the
* specific language governing permissions and limitations
* under the License.
 */

package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	model "github.com/apache/airavata/api/credentials/model"
)

// parsedSecret is a validated secret: its typed value, public attributes and expiry.
type parsedSecret struct {
	value     any
	public    model.PublicAttrs
	expiresAt *int64
}

// kindSpec validates and decodes one kind's secret; kinds below is the only list of kinds.
type kindSpec func(raw []byte) (parsedSecret, error)

var kinds = map[model.Kind]kindSpec{
	model.KindAWSAccessKey: parseAWSAccessKey,
}

// Kinds lists the credential kinds this server accepts, sorted.
func Kinds() []model.Kind {
	out := make([]model.Kind, 0, len(kinds))
	for k := range kinds {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func parseSecret(kind model.Kind, raw []byte) (parsedSecret, error) {
	spec, ok := kinds[kind]
	if !ok {
		return parsedSecret{}, fmt.Errorf("unknown credential kind %q", kind)
	}
	return spec(raw)
}

func strictDecode(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("secret is not a valid object for this kind: %v", err)
	}
	return nil
}

func required(fields map[string]string) error {
	var missing []string
	for name, v := range fields {
		if strings.TrimSpace(v) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return fmt.Errorf("secret is missing %s", strings.Join(missing, ", "))
}

func parseAWSAccessKey(raw []byte) (parsedSecret, error) {
	var s model.AWSAccessKey
	if err := strictDecode(raw, &s); err != nil {
		return parsedSecret{}, err
	}
	if err := required(map[string]string{"accessKeyId": s.AccessKeyID, "secretAccessKey": s.SecretAccessKey}); err != nil {
		return parsedSecret{}, err
	}
	return parsedSecret{value: s, public: model.PublicAttrs{"accessKeyId": s.AccessKeyID}}, nil
}
