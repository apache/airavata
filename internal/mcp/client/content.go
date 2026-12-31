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

package client

import (
	"context"
	"io"
	"net/http"
)

// maxErrorBody bounds how much of a failed download's answer is read for its message.
const maxErrorBody = 64 << 10

// OpenContent streams a data product's content: a file as it is, a directory as a zip
// archive. size is -1 when airavata-server does not say. The caller closes the body.
func OpenContent(ctx context.Context, api *ClientWithResponses, id DataProductId) (body io.ReadCloser, size int64, err error) {
	resp, err := api.DownloadDataProductContent(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, 0, apiError(resp.StatusCode, b)
	}
	return resp.Body, resp.ContentLength, nil
}
