-- name: CreateBusinessTrip :exec
INSERT INTO business_trips (id, user_id, start_date, end_date, destination, purpose, comment)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetBusinessTrip :one
SELECT * FROM business_trips WHERE id = ?;

-- name: LockBusinessTrip :one
SELECT * FROM business_trips WHERE id = ? FOR UPDATE;

-- name: ListBusinessTripsForPeriod :many
SELECT * FROM business_trips
WHERE user_id = ? AND start_date <= sqlc.arg(period_end) AND end_date >= sqlc.arg(period_start)
ORDER BY start_date DESC, id;

-- name: ListAllBusinessTripsForPeriod :many
SELECT * FROM business_trips
WHERE (sqlc.arg(user_id) = '' OR user_id = sqlc.arg(user_id))
  AND start_date <= sqlc.arg(period_end) AND end_date >= sqlc.arg(period_start)
ORDER BY start_date DESC, id;

-- name: UpdateBusinessTrip :exec
UPDATE business_trips SET start_date = ?, end_date = ?, destination = ?, purpose = ?, comment = ? WHERE id = ?;

-- name: DeleteBusinessTrip :exec
DELETE FROM business_trips WHERE id = ?;

-- name: GetBusinessTripOwnerID :one
SELECT user_id FROM business_trips WHERE id = ?;

-- name: ListBusinessTripIDsByUser :many
SELECT id FROM business_trips WHERE user_id = ?;
