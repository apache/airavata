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

package dto

import (
	model "github.com/apache/airavata/api/data/model"
)

// AiravataDataStorageResponse is the read model for a user's storage on the Airavata
// host. The directory it lives in is left out: data products on it carry paths
// relative to it, so a caller never needs, and is never shown, the host's layout.
type AiravataDataStorageResponse struct {
	DataID            string  `json:"dataId"`
	DataName          *string `json:"dataName"`
	DataExpiryTimeout *int    `json:"dataExpiryTimeout"`
	OwnerID           *string `json:"ownerId"`
}

// ToAiravataDataStorageResponse converts the entity to its read model.
func ToAiravataDataStorageResponse(s *model.AiravataDataStorage) AiravataDataStorageResponse {
	return AiravataDataStorageResponse{
		DataID:            s.ID,
		DataName:          s.Name,
		DataExpiryTimeout: s.DataExpiryTimeout,
		OwnerID:           s.OwnerID,
	}
}
