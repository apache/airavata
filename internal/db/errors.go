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

package db

import (
	"errors"

	"gorm.io/gorm"
)

// SQLite reports a RESTRICT foreign key as SQLITE_CONSTRAINT_TRIGGER; PostgreSQL uses SQLSTATE 23503.
const (
	sqliteConstraintForeignKey = 787
	sqliteConstraintTrigger    = 1811
	postgresForeignKeyViolated = "23503"
)

// IsForeignKeyViolation reports a write refused because a row still references its target; gdb may be nil.
func IsForeignKeyViolation(gdb *gorm.DB, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return true
	}
	var pg interface{ SQLState() string }
	if errors.As(err, &pg) && pg.SQLState() == postgresForeignKeyViolated {
		return true
	}
	var lite interface{ Code() int }
	if errors.As(err, &lite) {
		if c := lite.Code(); c == sqliteConstraintForeignKey || c == sqliteConstraintTrigger {
			return true
		}
	}
	if gdb != nil {
		if t, ok := gdb.Dialector.(gorm.ErrorTranslator); ok {
			return errors.Is(t.Translate(err), gorm.ErrForeignKeyViolated)
		}
	}
	return false
}
