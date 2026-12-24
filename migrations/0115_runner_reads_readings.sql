-- +goose Up
-- The fill pass of ot scheduler (ot_runner) reads which days of a stock hold an implied volatility through the read view
-- of the readings (package presence), as it reads the bars and rates (0081).
GRANT SELECT ON rd.reading_r1 TO ot_runner;

-- +goose Down
REVOKE SELECT ON rd.reading_r1 FROM ot_runner;
