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

package repository

import "context"

type DataStorageRepo[S any] interface {
	FindByID(ctx context.Context, id string) (*S, error)
}

// StorageLookup finds a storage by ID when the storage type is only known at run
// time. The result is the typed storage pointer (for example *model.SCPDataStorage),
// or nil with an error when there is none.
type StorageLookup interface {
	FindByID(ctx context.Context, id string) (any, error)
}

// LookupOf adapts a typed FindByID, such as a repository's method value, to a
// StorageLookup.
func LookupOf[S any](find func(ctx context.Context, id string) (*S, error)) StorageLookup {
	return storageLookup[S](find)
}

type storageLookup[S any] func(ctx context.Context, id string) (*S, error)

func (f storageLookup[S]) FindByID(ctx context.Context, id string) (any, error) {
	s, err := f(ctx, id)
	if err != nil || s == nil {
		// A nil *S in an interface would not compare equal to nil.
		return nil, err
	}
	return s, nil
}
