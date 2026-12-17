package chronolayout

import (
	"context"
	"errors"
	"math"
)

const lpEpsilon = 1e-9

type lpConstraint struct {
	terms map[int]float64
	min   float64
}

type lpModel struct {
	objective   []float64
	constraints []lpConstraint
}

func (model *lpModel) variable(objective float64) int {
	index := len(model.objective)
	model.objective = append(model.objective, objective)
	return index
}

func (model *lpModel) constraint(terms map[int]float64, minimum float64) {
	model.constraints = append(model.constraints, lpConstraint{terms: terms, min: minimum})
}

func solveLP(ctx context.Context, model lpModel, maximize bool) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n := len(model.objective)
	if n == 0 {
		return []float64{}, nil
	}
	rows := make([][]float64, len(model.constraints))
	rhs := make([]float64, len(model.constraints))
	for i, constraint := range model.constraints {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows[i] = make([]float64, n)
		for variable, coefficient := range constraint.terms {
			if variable >= 0 && variable < n {
				rows[i][variable] = -coefficient
			}
		}
		rhs[i] = -constraint.min
	}
	objective := append([]float64(nil), model.objective...)
	if !maximize {
		for i := range objective {
			objective[i] = -objective[i]
		}
	}
	t := newSimplex(ctx, rows, rhs, objective)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.solve()
}

type simplexTableau struct {
	ctx           context.Context
	rows, columns int
	basic         []int
	nonbasic      []int
	table         [][]float64
}

func newSimplex(ctx context.Context, a [][]float64, b, c []float64) *simplexTableau {
	m, n := len(b), len(c)
	t := &simplexTableau{
		ctx: ctx, rows: m, columns: n,
		basic: make([]int, m), nonbasic: make([]int, n+1),
		table: make([][]float64, m+2),
	}
	for i := range t.table {
		if ctx.Err() != nil {
			return t
		}
		t.table[i] = make([]float64, n+2)
	}
	for i := 0; i < m; i++ {
		copy(t.table[i], a[i])
		t.basic[i] = n + i
		t.table[i][n] = -1
		t.table[i][n+1] = b[i]
	}
	for j := 0; j < n; j++ {
		t.nonbasic[j] = j
		t.table[m][j] = -c[j]
	}
	t.nonbasic[n] = -1
	t.table[m+1][n] = 1
	return t
}

func (t *simplexTableau) pivot(row, column int) error {
	inv := 1 / t.table[row][column]
	for i := 0; i < t.rows+2; i++ {
		// Return before the next block of dense row updates if this plan is
		// obsolete. A partially pivoted tableau is discarded by its caller.
		if i&15 == 0 {
			if err := t.ctx.Err(); err != nil {
				return err
			}
		}
		if i == row {
			continue
		}
		for j := 0; j < t.columns+2; j++ {
			if j != column {
				t.table[i][j] -= t.table[row][j] * t.table[i][column] * inv
			}
		}
	}
	for j := 0; j < t.columns+2; j++ {
		if j != column {
			t.table[row][j] *= inv
		}
	}
	for i := 0; i < t.rows+2; i++ {
		if i != row {
			t.table[i][column] *= -inv
		}
	}
	t.table[row][column] = inv
	t.basic[row], t.nonbasic[column] = t.nonbasic[column], t.basic[row]
	return nil
}

func (t *simplexTableau) simplex(phase int) (bool, error) {
	objectiveRow := t.rows
	if phase == 1 {
		objectiveRow = t.rows + 1
	}
	for {
		if err := t.ctx.Err(); err != nil {
			return false, err
		}
		entering := -1
		for column := 0; column <= t.columns; column++ {
			if phase == 2 && t.nonbasic[column] == -1 {
				continue
			}
			if entering < 0 || t.table[objectiveRow][column] < t.table[objectiveRow][entering]-lpEpsilon ||
				(math.Abs(t.table[objectiveRow][column]-t.table[objectiveRow][entering]) <= lpEpsilon && t.nonbasic[column] < t.nonbasic[entering]) {
				entering = column
			}
		}
		if entering < 0 || t.table[objectiveRow][entering] >= -lpEpsilon {
			return true, nil
		}
		leaving := -1
		for row := 0; row < t.rows; row++ {
			if t.table[row][entering] <= lpEpsilon {
				continue
			}
			if leaving < 0 {
				leaving = row
				continue
			}
			ratio := t.table[row][t.columns+1] / t.table[row][entering]
			best := t.table[leaving][t.columns+1] / t.table[leaving][entering]
			if ratio < best-lpEpsilon ||
				(math.Abs(ratio-best) <= lpEpsilon && t.basic[row] < t.basic[leaving]) {
				leaving = row
			}
		}
		if leaving < 0 {
			return false, nil
		}
		if err := t.pivot(leaving, entering); err != nil {
			return false, err
		}
	}
}

func (t *simplexTableau) solve() ([]float64, error) {
	if t.rows == 0 {
		for _, coefficient := range t.table[t.rows][:t.columns] {
			if coefficient < -lpEpsilon {
				return nil, errors.New("linear program is unbounded")
			}
		}
		return make([]float64, t.columns), nil
	}
	row := 0
	for i := 1; i < t.rows; i++ {
		if t.table[i][t.columns+1] < t.table[row][t.columns+1] {
			row = i
		}
	}
	if t.table[row][t.columns+1] < -lpEpsilon {
		if err := t.pivot(row, t.columns); err != nil {
			return nil, err
		}
		feasible, err := t.simplex(1)
		if err != nil {
			return nil, err
		}
		if !feasible || t.table[t.rows+1][t.columns+1] < -lpEpsilon {
			return nil, errors.New("linear program is infeasible")
		}
		if math.Abs(t.table[t.rows+1][t.columns+1]) > lpEpsilon {
			return nil, errors.New("linear program is infeasible")
		}
		for i := 0; i < t.rows; i++ {
			if t.basic[i] != -1 {
				continue
			}
			entering := 0
			for j := 1; j <= t.columns; j++ {
				if t.table[i][j] < t.table[i][entering]-lpEpsilon ||
					(math.Abs(t.table[i][j]-t.table[i][entering]) <= lpEpsilon && t.nonbasic[j] < t.nonbasic[entering]) {
					entering = j
				}
			}
			if err := t.pivot(i, entering); err != nil {
				return nil, err
			}
		}
	}
	bounded, err := t.simplex(2)
	if err != nil {
		return nil, err
	}
	if !bounded {
		return nil, errors.New("linear program is unbounded")
	}
	solution := make([]float64, t.columns)
	for i := 0; i < t.rows; i++ {
		if t.basic[i] >= 0 && t.basic[i] < t.columns {
			solution[t.basic[i]] = t.table[i][t.columns+1]
		}
	}
	return solution, nil
}
