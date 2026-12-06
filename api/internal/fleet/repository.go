package fleet

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxSlugAttempts = 50

var (
	ErrNotFound     = errors.New("not found")
	ErrPlateTaken   = errors.New("plate number already registered")
	ErrLicenseTaken = errors.New("license number already registered")
	ErrKtpTaken     = errors.New("KTP number already registered")
	ErrOverlap      = errors.New("block overlaps an existing block")
)

type BookingConflict struct {
	Codes []string
}

func (c *BookingConflict) Error() string {
	return "conflicts with active bookings: " + strings.Join(c.Codes, ", ")
}

type Car struct {
	ID                  int64     `json:"-"`
	PublicID            string    `json:"id"`
	Slug                string    `json:"slug"`
	PlateNumber         string    `json:"plate_number"`
	Brand               string    `json:"brand"`
	Model               string    `json:"model"`
	Year                int       `json:"year"`
	Category            string    `json:"category"`
	Transmission        string    `json:"transmission"`
	Seats               int       `json:"seats"`
	FuelType            string    `json:"fuel_type"`
	DailyRate           int64     `json:"daily_rate"`
	DriverDailyFee      int64     `json:"driver_daily_fee"`
	WithDriverDailyRate int64     `json:"with_driver_daily_rate"`
	Description         *string   `json:"description"`
	Status              string    `json:"status"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type Photo struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Position int    `json:"position"`
}

type CarDetail struct {
	Car
	Photos []Photo `json:"photos"`
}

type Driver struct {
	ID               int64     `json:"-"`
	PublicID         string    `json:"id"`
	FullName         string    `json:"full_name"`
	Phone            string    `json:"phone"`
	LicenseNumber    string    `json:"license_number"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	KtpNumber        *string   `json:"ktp_number"`
	Email            *string   `json:"email"`
	Phone2           *string   `json:"phone2"`
	Address          *string   `json:"address"`
	BirthDate        *string   `json:"birth_date"`
	LicenseClass     *string   `json:"license_class"`
	LicenseExpiresOn *string   `json:"license_expires_on"`
	EmergencyName    *string   `json:"emergency_name"`
	EmergencyPhone   *string   `json:"emergency_phone"`
	Notes            *string   `json:"notes"`
	HasLicensePhoto  bool      `json:"has_license_photo"`
	HasKtpPhoto      bool      `json:"has_ktp_photo"`
	Complete         bool      `json:"complete"`
	DailyWage        *int64    `json:"daily_wage"`
}

type Block struct {
	ID        string    `json:"id"`
	StartDate string    `json:"start_date"`
	EndDate   string    `json:"end_date"`
	Reason    *string   `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type CarFilter struct {
	Status   *string
	Category *string
	Query    *string
	Limit    int
	Offset   int
}

type DriverFilter struct {
	Status *string
	Query  *string
	Limit  int
	Offset int
}

type CarFields struct {
	PlateNumber         *string
	Brand               *string
	Model               *string
	Year                *int
	Category            *string
	Transmission        *string
	Seats               *int
	FuelType            *string
	DailyRate           *int64
	DriverDailyFee      *int64
	WithDriverDailyRate *int64
	Description         *string
	Status              *string
}

type DriverFields struct {
	FullName         *string
	Phone            *string
	LicenseNumber    *string
	Status           *string
	KtpNumber        *string
	Email            *string
	Phone2           *string
	Address          *string
	BirthDate        *string
	LicenseClass     *string
	LicenseExpiresOn *string
	EmergencyName    *string
	EmergencyPhone   *string
	Notes            *string
	DailyWage        *int64
}

type Repository struct {
	db *pgxpool.Pool
}

const carColumns = `c.id, c.public_id::text, c.slug, c.plate_number, c.brand, c.model, c.year, c.category, c.transmission,
	c.seats, c.fuel_type, c.daily_rate, c.driver_daily_fee, COALESCE(c.with_driver_daily_rate, c.daily_rate + c.driver_daily_fee), c.description, c.status, c.created_at, c.updated_at`

const driverColumns = `d.id, d.public_id::text, d.full_name, d.phone, d.license_number, d.status, d.created_at, d.updated_at,
	d.ktp_number, d.email, d.phone2, d.address, to_char(d.birth_date, 'YYYY-MM-DD'), d.license_class,
	to_char(d.license_expires_on, 'YYYY-MM-DD'), d.emergency_name, d.emergency_phone, d.notes,
	d.license_photo_path IS NOT NULL, d.ktp_photo_path IS NOT NULL, d.complete, d.daily_wage`

const expireStaleHolds = `WITH expired AS (
		UPDATE bookings SET status = 'expired'
		WHERE status = 'held' AND hold_expires_at <= now() AND (car_id = $1 OR driver_id = $2)
		RETURNING id)
	INSERT INTO booking_events (booking_id, from_status, to_status, note)
	SELECT id, 'held', 'expired', 'hold expired' FROM expired`

const activeBookingStatuses = `status IN ('held', 'confirmed', 'picked_up')`

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) ListCars(ctx context.Context, filter CarFilter) ([]Car, int, error) {
	const where = `($1::text IS NULL OR c.status = $1)
		AND ($2::text IS NULL OR c.category = $2)
		AND ($3::text IS NULL OR strpos(lower(c.brand || ' ' || c.model || ' ' || c.plate_number), lower($3)) > 0)`
	rows, err := r.db.Query(ctx,
		`SELECT `+carColumns+`, count(*) OVER() FROM cars c WHERE `+where+`
		 ORDER BY c.created_at DESC, c.id DESC LIMIT $4 OFFSET $5`,
		filter.Status, filter.Category, filter.Query, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	cars := []Car{}
	total := 0
	for rows.Next() {
		var car Car
		if err := rows.Scan(append(carDests(&car), &total)...); err != nil {
			return nil, 0, err
		}
		cars = append(cars, car)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(cars) == 0 && filter.Offset > 0 {
		err = r.db.QueryRow(ctx, `SELECT count(*) FROM cars c WHERE `+where,
			filter.Status, filter.Category, filter.Query).Scan(&total)
	}
	return cars, total, err
}

func (r *Repository) FindCar(ctx context.Context, publicID string) (CarDetail, error) {
	var detail CarDetail
	err := r.db.QueryRow(ctx, `SELECT `+carColumns+` FROM cars c WHERE c.public_id = $1`, publicID).Scan(carDests(&detail.Car)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return CarDetail{}, ErrNotFound
	}
	if err != nil {
		return CarDetail{}, err
	}

	rows, err := r.db.Query(ctx, `SELECT public_id::text, url, position FROM car_photos WHERE car_id = $1 ORDER BY position, id`, detail.Car.ID)
	if err != nil {
		return CarDetail{}, err
	}
	defer rows.Close()

	detail.Photos = []Photo{}
	for rows.Next() {
		var photo Photo
		if err := rows.Scan(&photo.ID, &photo.URL, &photo.Position); err != nil {
			return CarDetail{}, err
		}
		detail.Photos = append(detail.Photos, photo)
	}
	return detail, rows.Err()
}

func (r *Repository) CreateCar(ctx context.Context, baseSlug string, fields CarFields) (Car, error) {
	for attempt := 1; attempt <= maxSlugAttempts; attempt++ {
		slug := baseSlug
		if attempt > 1 {
			slug = fmt.Sprintf("%s-%d", baseSlug, attempt)
		}
		var car Car
		err := r.db.QueryRow(ctx,
			`INSERT INTO cars AS c (slug, plate_number, brand, model, year, category, transmission, seats,
			                        fuel_type, daily_rate, driver_daily_fee, with_driver_daily_rate, description, status)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			         CASE WHEN $14::bigint IS NOT NULL THEN GREATEST($14 - $10, 0) ELSE COALESCE($11, 0) END,
			         COALESCE($14, $10 + COALESCE($11, 0)), $12, COALESCE($13, 'active'))
			 RETURNING `+carColumns,
			slug, fields.PlateNumber, fields.Brand, fields.Model, fields.Year, fields.Category, fields.Transmission,
			fields.Seats, fields.FuelType, fields.DailyRate, fields.DriverDailyFee, fields.Description, fields.Status, fields.WithDriverDailyRate).
			Scan(carDests(&car)...)
		if err == nil {
			return car, nil
		}
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
			return Car{}, err
		}
		switch pgErr.ConstraintName {
		case "cars_plate_number_key":
			return Car{}, ErrPlateTaken
		case "cars_slug_key":
			continue
		}
		return Car{}, err
	}
	return Car{}, fmt.Errorf("no free slug for %q after %d attempts", baseSlug, maxSlugAttempts)
}

func (r *Repository) UpdateCar(ctx context.Context, publicID string, fields CarFields) (Car, error) {
	var car Car
	err := r.db.QueryRow(ctx,
		`UPDATE cars AS c SET
		   plate_number = COALESCE($2, c.plate_number), brand = COALESCE($3, c.brand), model = COALESCE($4, c.model),
		   year = COALESCE($5, c.year), category = COALESCE($6, c.category), transmission = COALESCE($7, c.transmission),
		   seats = COALESCE($8, c.seats), fuel_type = COALESCE($9, c.fuel_type), daily_rate = COALESCE($10, c.daily_rate),
		   driver_daily_fee = CASE WHEN $14::bigint IS NOT NULL THEN GREATEST($14 - COALESCE($10, c.daily_rate), 0) ELSE COALESCE($11, c.driver_daily_fee) END,
		   with_driver_daily_rate = COALESCE($14, CASE WHEN $10::bigint IS NOT NULL OR $11::bigint IS NOT NULL THEN COALESCE($10, c.daily_rate) + COALESCE($11, c.driver_daily_fee) ELSE c.with_driver_daily_rate END),
		   description = COALESCE($12, c.description),
		   status = COALESCE($13, c.status)
		 WHERE c.public_id = $1
		 RETURNING `+carColumns,
		publicID, fields.PlateNumber, fields.Brand, fields.Model, fields.Year, fields.Category, fields.Transmission,
		fields.Seats, fields.FuelType, fields.DailyRate, fields.DriverDailyFee, fields.Description, fields.Status, fields.WithDriverDailyRate).
		Scan(carDests(&car)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Car{}, ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "cars_plate_number_key" {
		return Car{}, ErrPlateTaken
	}
	return car, err
}

func (r *Repository) AddPhoto(ctx context.Context, carPublicID string, url string, position *int) (Photo, error) {
	var photo Photo
	err := r.db.QueryRow(ctx,
		`INSERT INTO car_photos (car_id, url, position)
		 SELECT c.id, $2, COALESCE($3, (SELECT COALESCE(max(p.position) + 1, 0) FROM car_photos p WHERE p.car_id = c.id))
		 FROM cars c WHERE c.public_id = $1
		 RETURNING public_id::text, url, position`, carPublicID, url, position).Scan(&photo.ID, &photo.URL, &photo.Position)
	if errors.Is(err, pgx.ErrNoRows) {
		return Photo{}, ErrNotFound
	}
	return photo, err
}

func (r *Repository) DeletePhoto(ctx context.Context, carPublicID, photoPublicID string) (string, error) {
	var url string
	err := r.db.QueryRow(ctx, `DELETE FROM car_photos WHERE public_id = $1 AND car_id = (SELECT id FROM cars WHERE public_id = $2) RETURNING url`, photoPublicID, carPublicID).Scan(&url)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return url, err
}

func (r *Repository) ListDrivers(ctx context.Context, filter DriverFilter) ([]Driver, int, error) {
	const where = `($1::text IS NULL OR d.status = $1)
		AND ($2::text IS NULL OR strpos(lower(d.full_name || ' ' || d.license_number), lower($2)) > 0)`
	rows, err := r.db.Query(ctx,
		`SELECT `+driverColumns+`, count(*) OVER() FROM drivers d WHERE `+where+`
		 ORDER BY d.full_name, d.id LIMIT $3 OFFSET $4`,
		filter.Status, filter.Query, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	drivers := []Driver{}
	total := 0
	for rows.Next() {
		var driver Driver
		if err := rows.Scan(append(driverDests(&driver), &total)...); err != nil {
			return nil, 0, err
		}
		drivers = append(drivers, driver)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(drivers) == 0 && filter.Offset > 0 {
		err = r.db.QueryRow(ctx, `SELECT count(*) FROM drivers d WHERE `+where, filter.Status, filter.Query).Scan(&total)
	}
	return drivers, total, err
}

func (r *Repository) CreateDriver(ctx context.Context, fields DriverFields) (Driver, error) {
	set := driverSet(fields, 1)
	columns := make([]string, 0, len(set.columns))
	placeholders := make([]string, 0, len(set.columns))
	for index, column := range set.columns {
		columns = append(columns, column)
		placeholders = append(placeholders, set.values[index])
	}
	var driver Driver
	err := r.db.QueryRow(ctx,
		`INSERT INTO drivers AS d (`+strings.Join(columns, ", ")+`) VALUES (`+strings.Join(placeholders, ", ")+`) RETURNING `+driverColumns,
		set.args...).Scan(driverDests(&driver)...)
	return driver, mapDriverError(err)
}

func (r *Repository) UpdateDriver(ctx context.Context, publicID string, fields DriverFields) (Driver, error) {
	set := driverSet(fields, 2)
	assignments := make([]string, 0, len(set.columns))
	for index, column := range set.columns {
		assignments = append(assignments, column+" = "+set.values[index])
	}
	args := append([]any{publicID}, set.args...)
	var driver Driver
	err := r.db.QueryRow(ctx,
		`UPDATE drivers AS d SET `+strings.Join(assignments, ", ")+` WHERE d.public_id = $1 RETURNING `+driverColumns,
		args...).Scan(driverDests(&driver)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Driver{}, ErrNotFound
	}
	return driver, mapDriverError(err)
}

func (r *Repository) ListMaintenance(ctx context.Context, carPublicID string) ([]Block, error) {
	return r.listBlocks(ctx, "maintenance_blocks", "car_id", "cars", carPublicID)
}

func (r *Repository) ListDriverBlocks(ctx context.Context, driverPublicID string) ([]Block, error) {
	return r.listBlocks(ctx, "driver_blocks", "driver_id", "drivers", driverPublicID)
}

func (r *Repository) CreateMaintenance(ctx context.Context, carPublicID string, start, end time.Time, reason *string) (Block, error) {
	return r.createBlock(ctx, blockTarget{
		ownerTable: "cars", blockTable: "maintenance_blocks", ownerColumn: "car_id",
		bookingColumn: "car_id", expireCar: true,
	}, carPublicID, start, end, reason)
}

func (r *Repository) CreateDriverBlock(ctx context.Context, driverPublicID string, start, end time.Time, reason *string) (Block, error) {
	return r.createBlock(ctx, blockTarget{
		ownerTable: "drivers", blockTable: "driver_blocks", ownerColumn: "driver_id",
		bookingColumn: "driver_id", expireCar: false,
	}, driverPublicID, start, end, reason)
}

func (r *Repository) DeleteMaintenance(ctx context.Context, carPublicID, blockPublicID string) error {
	return r.deleteBlock(ctx, "maintenance_blocks", "car_id", "cars", carPublicID, blockPublicID)
}

func (r *Repository) DeleteDriverBlock(ctx context.Context, driverPublicID, blockPublicID string) error {
	return r.deleteBlock(ctx, "driver_blocks", "driver_id", "drivers", driverPublicID, blockPublicID)
}

type blockTarget struct {
	ownerTable    string
	blockTable    string
	ownerColumn   string
	bookingColumn string
	expireCar     bool
}

func (r *Repository) listBlocks(ctx context.Context, table, column, ownerTable, ownerPublicID string) ([]Block, error) {
	var ownerID int64
	var exists bool
	if err := r.db.QueryRow(ctx, fmt.Sprintf(`SELECT COALESCE(max(id), 0), count(*) > 0 FROM %s WHERE public_id = $1`, ownerTable), ownerPublicID).Scan(&ownerID, &exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}

	rows, err := r.db.Query(ctx,
		fmt.Sprintf(`SELECT public_id::text, lower(period), upper(period), reason, created_at FROM %s WHERE %s = $1 ORDER BY lower(period), id`, table, column),
		ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	blocks := []Block{}
	for rows.Next() {
		block, err := scanBlock(rows)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}
	return blocks, rows.Err()
}

func (r *Repository) createBlock(ctx context.Context, target blockTarget, ownerPublicID string, start, end time.Time, reason *string) (Block, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Block{}, err
	}
	defer tx.Rollback(ctx)

	var ownerID int64
	err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT id FROM %s WHERE public_id = $1 FOR UPDATE`, target.ownerTable), ownerPublicID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Block{}, ErrNotFound
	}
	if err != nil {
		return Block{}, err
	}

	carID, driverID := int64(-1), int64(-1)
	if target.expireCar {
		carID = ownerID
	} else {
		driverID = ownerID
	}
	if _, err := tx.Exec(ctx, expireStaleHolds, carID, driverID); err != nil {
		return Block{}, err
	}

	rows, err := tx.Query(ctx,
		fmt.Sprintf(`SELECT code FROM bookings WHERE %s = $1 AND %s AND period && daterange($2::date, $3::date, '[)') ORDER BY code`,
			target.bookingColumn, activeBookingStatuses), ownerID, start, end)
	if err != nil {
		return Block{}, err
	}
	conflict := &BookingConflict{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			rows.Close()
			return Block{}, err
		}
		conflict.Codes = append(conflict.Codes, code)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Block{}, err
	}
	if len(conflict.Codes) > 0 {
		return Block{}, conflict
	}

	row := tx.QueryRow(ctx,
		fmt.Sprintf(`INSERT INTO %s (%s, period, reason) VALUES ($1, daterange($2::date, $3::date, '[)'), $4)
		 RETURNING public_id::text, lower(period), upper(period), reason, created_at`, target.blockTable, target.ownerColumn),
		ownerID, start, end, reason)
	block, err := scanBlock(row)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
		return Block{}, ErrOverlap
	}
	if err != nil {
		return Block{}, err
	}
	return block, tx.Commit(ctx)
}

func (r *Repository) deleteBlock(ctx context.Context, table, column, ownerTable, ownerPublicID, blockPublicID string) error {
	tag, err := r.db.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE public_id = $1 AND %s = (SELECT id FROM %s WHERE public_id = $2)`, table, column, ownerTable), blockPublicID, ownerPublicID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func scanBlock(row pgx.Row) (Block, error) {
	var block Block
	var start, end time.Time
	if err := row.Scan(&block.ID, &start, &end, &block.Reason, &block.CreatedAt); err != nil {
		return Block{}, err
	}
	block.StartDate = start.Format(time.DateOnly)
	block.EndDate = end.Format(time.DateOnly)
	return block, nil
}

func carDests(car *Car) []any {
	return []any{&car.ID, &car.PublicID, &car.Slug, &car.PlateNumber, &car.Brand, &car.Model, &car.Year, &car.Category,
		&car.Transmission, &car.Seats, &car.FuelType, &car.DailyRate, &car.DriverDailyFee, &car.WithDriverDailyRate,
		&car.Description, &car.Status, &car.CreatedAt, &car.UpdatedAt}
}

func driverDests(driver *Driver) []any {
	return []any{&driver.ID, &driver.PublicID, &driver.FullName, &driver.Phone, &driver.LicenseNumber,
		&driver.Status, &driver.CreatedAt, &driver.UpdatedAt,
		&driver.KtpNumber, &driver.Email, &driver.Phone2, &driver.Address, &driver.BirthDate, &driver.LicenseClass,
		&driver.LicenseExpiresOn, &driver.EmergencyName, &driver.EmergencyPhone, &driver.Notes,
		&driver.HasLicensePhoto, &driver.HasKtpPhoto, &driver.Complete, &driver.DailyWage}
}

func mapLicenseError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "drivers_license_number_key" {
		return ErrLicenseTaken
	}
	return err
}

func (r *Repository) CarIDBySlug(ctx context.Context, slug string) (string, error) {
	var publicID string
	err := r.db.QueryRow(ctx, `SELECT public_id::text FROM cars WHERE slug = $1`, slug).Scan(&publicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return publicID, err
}

func (r *Repository) DeleteCars(ctx context.Context, publicIDs []string) ([]string, []string, error) {
	rows, err := r.db.Query(ctx,
		`DELETE FROM cars c
		 WHERE c.public_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.car_id = c.id)
		 RETURNING c.public_id::text, COALESCE((SELECT array_agg(p.url) FROM car_photos p WHERE p.car_id = c.id), '{}')`, publicIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var deleted, urls []string
	for rows.Next() {
		var id string
		var photoURLs []string
		if err := rows.Scan(&id, &photoURLs); err != nil {
			return nil, nil, err
		}
		deleted = append(deleted, id)
		urls = append(urls, photoURLs...)
	}
	return deleted, urls, rows.Err()
}

func (r *Repository) CarExists(ctx context.Context, publicID string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cars WHERE public_id = $1)`, publicID).Scan(&exists)
	return exists, err
}

func (r *Repository) GetDriver(ctx context.Context, publicID string) (Driver, error) {
	var driver Driver
	err := r.db.QueryRow(ctx, `SELECT `+driverColumns+` FROM drivers d WHERE d.public_id = $1`, publicID).Scan(driverDests(&driver)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Driver{}, ErrNotFound
	}
	return driver, err
}

type assignments struct {
	columns []string
	values  []string
	args    []any
}

func driverSet(fields DriverFields, firstArg int) assignments {
	var set assignments
	add := func(column string, value *string, cast string) {
		if value == nil {
			return
		}
		set.columns = append(set.columns, column)
		if *value == "" {
			set.values = append(set.values, "NULL")
			return
		}
		set.args = append(set.args, *value)
		set.values = append(set.values, fmt.Sprintf("$%d%s", firstArg+len(set.args)-1, cast))
	}
	add("full_name", fields.FullName, "")
	add("phone", fields.Phone, "")
	add("license_number", fields.LicenseNumber, "")
	add("status", fields.Status, "")
	add("ktp_number", fields.KtpNumber, "")
	add("email", fields.Email, "")
	add("phone2", fields.Phone2, "")
	add("address", fields.Address, "")
	add("birth_date", fields.BirthDate, "::date")
	add("license_class", fields.LicenseClass, "")
	add("license_expires_on", fields.LicenseExpiresOn, "::date")
	add("emergency_name", fields.EmergencyName, "")
	add("emergency_phone", fields.EmergencyPhone, "")
	add("notes", fields.Notes, "")
	if fields.DailyWage != nil {
		set.columns = append(set.columns, "daily_wage")
		set.args = append(set.args, *fields.DailyWage)
		set.values = append(set.values, fmt.Sprintf("$%d", firstArg+len(set.args)-1))
	}
	return set
}

func mapDriverError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "drivers_ktp_number_key" {
		return ErrKtpTaken
	}
	return mapLicenseError(err)
}

func (r *Repository) DeleteDrivers(ctx context.Context, publicIDs []string) ([]string, []string, error) {
	rows, err := r.db.Query(ctx,
		`DELETE FROM drivers d
		 WHERE d.public_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.driver_id = d.id)
		 RETURNING d.public_id::text, d.license_photo_path, d.ktp_photo_path`, publicIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var deleted, paths []string
	for rows.Next() {
		var id string
		var license, ktp *string
		if err := rows.Scan(&id, &license, &ktp); err != nil {
			return nil, nil, err
		}
		deleted = append(deleted, id)
		for _, path := range []*string{license, ktp} {
			if path != nil {
				paths = append(paths, *path)
			}
		}
	}
	return deleted, paths, rows.Err()
}

func (r *Repository) DriverExists(ctx context.Context, publicID string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM drivers WHERE public_id = $1)`, publicID).Scan(&exists)
	return exists, err
}

func (r *Repository) DriverDocumentPath(ctx context.Context, publicID, kind string) (*string, error) {
	column, ok := documentColumns[kind]
	if !ok {
		return nil, ErrNotFound
	}
	var path *string
	err := r.db.QueryRow(ctx, `SELECT `+column+` FROM drivers WHERE public_id = $1`, publicID).Scan(&path)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return path, err
}

func (r *Repository) SetDriverDocument(ctx context.Context, publicID, kind, path string) (Driver, *string, error) {
	column, ok := documentColumns[kind]
	if !ok {
		return Driver{}, nil, ErrNotFound
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Driver{}, nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var previous *string
	err = tx.QueryRow(ctx, `SELECT `+column+` FROM drivers WHERE public_id = $1 FOR UPDATE`, publicID).Scan(&previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return Driver{}, nil, ErrNotFound
	}
	if err != nil {
		return Driver{}, nil, err
	}
	var driver Driver
	err = tx.QueryRow(ctx, `UPDATE drivers AS d SET `+column+` = $2 WHERE d.public_id = $1 RETURNING `+driverColumns, publicID, path).Scan(driverDests(&driver)...)
	if err != nil {
		return Driver{}, nil, err
	}
	return driver, previous, tx.Commit(ctx)
}

var documentColumns = map[string]string{"license": "license_photo_path", "ktp": "ktp_photo_path"}
