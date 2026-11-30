package tracker

import (
	"cmp"
	"slices"
)

func compareTasks(a, b Task) int {
	return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.Number, b.Number))
}

// columnOf returns indexes of task with given status, ordered by (rank, number),
// leaving out index skip (-1 skips nothing).
func columnOf(tasks []Task, status Status, skip int) []int {
	var col []int
	for i, t := range tasks {
		if i != skip && t.Status == status {
			col = append(col, i)
		}
	}
	slices.SortFunc(col, func(a, b int) int { return compareTasks(tasks[a], tasks[b]) })
	return col
}

// changeSet collects the indexes of changed tasks, each once, in the order they were first added.
type changeSet []int

func (c *changeSet) add(i int) {
	if !slices.Contains(*c, i) {
		*c = append(*c, i)
	}
}

func setRanks(tasks []Task, col []int, changed *changeSet) {
	for rank, i := range col {
		if tasks[i].Rank != rank {
			tasks[i].Rank = rank
			changed.add(i)
		}
	}
}

// placeInColumn moves tasks[i] to index pos of column status, and renumbers the columns involved.
// It returns the indexes of the tasks that need saving.
func placeInColumn(tasks []Task, i int, status Status, pos int) changeSet {
	var changed changeSet
	from := tasks[i].Status
	col := columnOf(tasks, status, i)
	pos = max(0, min(pos, len(col)))
	col = slices.Insert(col, pos, i)
	if from != status {
		tasks[i].Status = status
		changed.add(i)
		setRanks(tasks, columnOf(tasks, from, i), &changed)
	}
	setRanks(tasks, col, &changed)
	return changed
}

// renumberWithout renumbers the column of tasks[i] as if the task were gone, and returns the indexes of the tasks
// whose rank changed.
func renumberWithout(tasks []Task, i int) changeSet {
	var changed changeSet
	setRanks(tasks, columnOf(tasks, tasks[i].Status, i), &changed)
	return changed
}
