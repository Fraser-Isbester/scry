// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import "github.com/fraser-isbester/bosun/internal/model1"

// SortBy sorts by a column, as the sort keys do: the choice is the user's, so
// a view's default does not take it back on the next update, and the rows are
// ordered now rather than at the next update. Unlike a sort key, asking again
// does not flip the order.
func (t *Table) SortBy(name string, asc bool) {
	t.setSortCol(model1.SortColumn{Name: name, ASC: asc})
	t.setMSort(true)
	t.initSelectedColumn()
	t.Refresh()
}

// SortCol returns the active sort column and direction.
func (t *Table) SortCol() model1.SortColumn {
	return t.getSortCol()
}
