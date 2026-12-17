package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/config"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/schema"
)

func (a *App) schema(ctx context.Context, args []string) int {
	if len(args) != 1 || (args[0] != "plan" && args[0] != "apply") {
		fmt.Fprintf(a.Stderr, "schema: expected plan or apply\n%s", usage)
		return ExitError
	}
	s, err := config.LoadAPI(a.Getenv)
	if err != nil {
		return a.fail(err)
	}
	log := a.logger("info")
	c, err := a.client(s, log)
	if err != nil {
		return a.fail(err)
	}
	cur, err := c.ReadSchema(ctx)
	if err != nil {
		return a.fail(err)
	}
	if args[0] == "plan" {
		plan := schema.Diff(catalog.Desired(), cur)
		fmt.Fprint(a.Stdout, plan.Text())
		switch {
		case len(plan.Conflicts) > 0:
			return ExitError
		case !plan.Empty():
			return ExitPending
		}
		return ExitOK
	}
	res, err := schema.Apply(ctx, c, catalog.Desired(), cur, log)
	if err != nil {
		var ce *schema.ConflictError
		if errors.As(err, &ce) {
			fmt.Fprintln(a.Stderr, "the project has attributes of another kind: fix them in Omnismith, schema apply never retypes")
		}
		return a.fail(err)
	}
	fmt.Fprintf(a.Stdout, "schema apply: %d actions done\n", len(res.Done))
	return ExitOK
}
