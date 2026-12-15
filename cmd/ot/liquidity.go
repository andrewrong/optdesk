package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflow"
	fl "github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func init() { register("liquidity", runLiquidity) }

const liquidityUsage = "usage: ot liquidity explain DAY (the two latest Wednesdays before DAY and the tightness state on DAY; reads only)"

func runLiquidity(a *app, args []string) error {
	if len(args) != 2 || args[0] != "explain" {
		return fmt.Errorf("%s", liquidityUsage)
	}
	day, err := time.Parse(schedDayLayout, args[1])
	if err != nil {
		return fmt.Errorf("%s: DAY %q is not YYYY-MM-DD", liquidityUsage, args[1])
	}
	if a.profile.Name == "demo" {
		return fmt.Errorf("liquidity explain needs a real profile; the demo profile opens no store")
	}
	env, err := a.envFile()
	if err != nil {
		return err
	}
	dsn := env[pagesDSNName]
	if dsn == "" {
		return fmt.Errorf("%s is missing in .env", pagesDSNName)
	}
	ctx := context.Background()
	ser, err := a.deps.openSeries(ctx, dsn)
	if err != nil {
		return causefDSN(err, dsn, "open series store with %s failed", pagesDSNName)
	}
	defer func() { _ = ser.Close() }()
	in, err := liquidityFlowInput(ctx, ser, day)
	if err != nil {
		return err
	}
	if _, err = io.WriteString(a.stdout, liquidityflow.Report(in, liquidityflow.Explain(in))); err != nil {
		return err
	}
	_, err = io.WriteString(a.stdout, a.liquidityStateText(ctx, env, ser, day))
	return err
}

// liquidityFlowInput reads the inputs of the split of the two latest Wednesdays before day.
func liquidityFlowInput(ctx context.Context, ser seriesRead, day time.Time) (fl.Input, error) {
	cur := wednesdayBefore(day)
	in := fl.Input{Prev: contracts.Day(cur.AddDate(0, 0, -7).Format(schedDayLayout)), Cur: contracts.Day(cur.Format(schedDayLayout)),
		PrevWeek: fl.Week{}, CurWeek: fl.Week{}, Levels: fl.Week{}}
	for _, id := range fl.FlowSeries {
		if err := readExact(ctx, ser, id, in.Prev, in.PrevWeek); err != nil {
			return in, err
		}
		if err := readExact(ctx, ser, id, in.Cur, in.CurWeek); err != nil {
			return in, err
		}
	}
	for _, id := range []string{fl.RRPONTSYD, fl.TLAACBW027SBOG} {
		if err := readLatest(ctx, ser, id, cur, in.Levels); err != nil {
			return in, err
		}
	}
	return in, nil
}

// wednesdayBefore is the latest Wednesday strictly before day.
func wednesdayBefore(day time.Time) time.Time {
	back := (int(day.Weekday()) - int(time.Wednesday) + 7) % 7
	if back == 0 {
		back = 7
	}
	return day.AddDate(0, 0, -back)
}

type seriesRead interface {
	SeriesPoints(ctx context.Context, seriesID string, from, to contracts.Day) ([]contracts.SeriesPoint, error)
}

// readExact puts the value of id observed on day into w; a day without a value leaves w without the key.
func readExact(ctx context.Context, r seriesRead, id string, day contracts.Day, w fl.Week) error {
	return readInto(ctx, r, id, day, day, w)
}

// readLatest puts the latest value of id within the seven days up to day into w.
func readLatest(ctx context.Context, r seriesRead, id string, day time.Time, w fl.Week) error {
	return readInto(ctx, r, id, contracts.Day(day.AddDate(0, 0, -7).Format(schedDayLayout)), contracts.Day(day.Format(schedDayLayout)), w)
}

// readInto keeps, of the points with a value, the latest observation day and on it the latest vintage.
func readInto(ctx context.Context, r seriesRead, id string, from, to contracts.Day, w fl.Week) error {
	pts, err := r.SeriesPoints(ctx, id, from, to)
	if err != nil {
		return fmt.Errorf("read %s failed: %w", id, err)
	}
	var best *contracts.SeriesPoint
	for i := range pts {
		p := &pts[i]
		if p.Value == nil || math.IsNaN(*p.Value) {
			continue
		}
		if best == nil || !p.ObservationDate.Before(best.ObservationDate.Time) {
			best = p
		}
	}
	if best != nil {
		w[id] = fl.Observation{Series: id, Day: contracts.Day(best.ObservationDate.Format(schedDayLayout)),
			Value: int64(math.Round(*best.Value)), IngestedAt: best.PublishedAt.UTC()}
	}
	return nil
}
