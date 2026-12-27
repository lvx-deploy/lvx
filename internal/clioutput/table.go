// Copyright 2026 Lucas Verdante
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package clioutput

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"lvx-deploy/internal/clioutput/styles"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

// ColumnInfo holds metadata about a column to display
type ColumnInfo struct {
	Header    string
	Order     int
	FieldPath []int // Indices to traverse nested structs
	Type      reflect.Type
}

// TableBuilder generates table data from struct slices
type TableBuilder struct {
	columns []ColumnInfo
}

// NewTableBuilder creates a new table builder for a given struct type
func NewTableBuilder(structType reflect.Type) *TableBuilder {
	if structType.Kind() == reflect.Pointer {
		structType = structType.Elem()
	}

	if structType.Kind() == reflect.Slice {
		structType = structType.Elem()
	}

	columns := discoverColumns(structType)
	sort.Slice(columns, func(i, j int) bool {
		return columns[i].Order < columns[j].Order
	})

	return &TableBuilder{columns: columns}
}

// BuildRows converts a slice of structs into table rows
func (tb *TableBuilder) BuildRows(structs any) ([][]string, error) {
	rowsValue := reflect.ValueOf(structs)
	if !rowsValue.IsValid() || rowsValue.Kind() != reflect.Slice {
		return nil, nil
	}

	var rows [][]string
	for i := 0; i < rowsValue.Len(); i++ {
		rowValue := rowsValue.Index(i)
		if rowValue.Kind() == reflect.Pointer {
			if rowValue.IsNil() {
				continue
			}
			rowValue = rowValue.Elem()
		}

		if rowValue.Kind() != reflect.Struct {
			continue
		}

		row := tb.buildRowFromColumns(rowValue)
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}

	return rows, nil
}

// Header returns the table header row
func (tb *TableBuilder) Header() []string {
	header := make([]string, len(tb.columns))
	for i, col := range tb.columns {
		header[i] = col.Header
	}
	return header
}

// Columns returns the discovered columns
func (tb *TableBuilder) Columns() []ColumnInfo {
	return tb.columns
}

// renderConsoleTable renders a rounded Lip Gloss table for console output.
func renderConsoleTable(sty *styles.Styles, headers []string, rows [][]string) string {
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		Headers(headers...).
		Rows(rows...)
	if sty != nil && sty.Enabled() {
		t = t.BorderStyle(sty.MutedStyle()).
			StyleFunc(func(row, col int) lipgloss.Style {
				if row == table.HeaderRow {
					return sty.BoldStyle()
				}
				return lipgloss.NewStyle()
			})
	}
	return t.String()
}

// FormatTable renders a table using the same styling as the console presenter.
func FormatTable(sty *styles.Styles, headers []string, rows [][]string) string {
	return renderConsoleTable(sty, headers, rows)
}

// discoverColumns walks the struct and nested structs to find all fields
// tagged with `text:"Header,order=N"` and returns them in a flat list
func discoverColumns(structType reflect.Type) []ColumnInfo {
	var columns []ColumnInfo
	walkStructForColumns(structType, []int{}, &columns)
	return columns
}

// walkStructForColumns recursively walks a struct and its nested structs,
// collecting all fields with a `text` tag
func walkStructForColumns(structType reflect.Type, pathIndices []int, columns *[]ColumnInfo) {
	if structType.Kind() == reflect.Pointer {
		structType = structType.Elem()
	}

	if structType.Kind() != reflect.Struct {
		return
	}

	for i := 0; i < structType.NumField(); i++ {
		field := structType.Field(i)
		if !field.IsExported() {
			continue
		}

		// Check if this field has a text tag
		if textTag := field.Tag.Get("text"); textTag != "" {
			header, order := parseTextTag(textTag)
			if header != "" {
				fieldPath := append(append([]int{}, pathIndices...), i)
				*columns = append(*columns, ColumnInfo{
					Header:    header,
					Order:     order,
					FieldPath: fieldPath,
					Type:      field.Type,
				})
			}
		}

		// Always recursively check nested structs, even if this field has a text tag
		fieldType := field.Type
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}
		if fieldType.Kind() == reflect.Struct {
			newPath := append(append([]int{}, pathIndices...), i)
			walkStructForColumns(fieldType, newPath, columns)
		}
	}
}

// parseTextTag parses a text tag like "Name,order=2" and returns the header and order
func parseTextTag(tag string) (string, int) {
	parts := strings.Split(tag, ",")
	header := strings.TrimSpace(parts[0])

	order := 999999 // default to end if no order specified
	for i := 1; i < len(parts); i++ {
		kv := strings.Split(parts[i], "=")
		if len(kv) == 2 && strings.TrimSpace(kv[0]) == "order" {
			if o, err := strconv.Atoi(strings.TrimSpace(kv[1])); err == nil {
				order = o
			}
		}
	}

	return header, order
}

// buildRowFromColumns traverses the struct using the FieldPath indices
// to extract values for each column
func (tb *TableBuilder) buildRowFromColumns(rowValue reflect.Value) []string {
	row := make([]string, len(tb.columns))

	for i, col := range tb.columns {
		val := rowValue
		for _, idx := range col.FieldPath {
			if val.Kind() == reflect.Pointer {
				if val.IsNil() {
					val = reflect.Value{}
					break
				}
				val = val.Elem()
			}
			if val.IsValid() && val.Kind() == reflect.Struct {
				val = val.Field(idx)
			} else {
				val = reflect.Value{}
				break
			}
		}

		if val.IsValid() {
			row[i] = fmt.Sprint(FormatValue(val))
		} else {
			row[i] = ""
		}
	}

	return row
}
