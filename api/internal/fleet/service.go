package fleet

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"

	"go-rent/api/internal/platform"
)

const maxBlockDays = 366

type CarListQuery struct {
	Status   *string `form:"status" binding:"omitempty,oneof=active inactive"`
	Category *string `form:"category" binding:"omitempty,oneof=city sedan suv mpv luxury"`
	Query    *string `form:"q" binding:"omitempty,max=100"`
	Page     int     `form:"page,default=1" binding:"gte=1"`
	PerPage  int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type DriverListQuery struct {
	Status  *string `form:"status" binding:"omitempty,oneof=active inactive"`
	Query   *string `form:"q" binding:"omitempty,max=100"`
	Page    int     `form:"page,default=1" binding:"gte=1"`
	PerPage int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type CreateCarInput struct {
	PlateNumber         string  `json:"plate_number" binding:"required,max=15"`
	Brand               string  `json:"brand" binding:"required,max=60"`
	Model               string  `json:"model" binding:"required,max=60"`
	Year                int     `json:"year" binding:"required,gte=1990,lte=2100"`
	Category            string  `json:"category" binding:"required,oneof=city sedan suv mpv luxury"`
	Transmission        string  `json:"transmission" binding:"required,oneof=manual automatic"`
	Seats               int     `json:"seats" binding:"required,gt=0,lte=20"`
	FuelType            string  `json:"fuel_type" binding:"required,oneof=petrol diesel electric hybrid"`
	DailyRate           *int64  `json:"daily_rate" binding:"required,gte=0,lte=100000000"`
	DriverDailyFee      *int64  `json:"driver_daily_fee" binding:"omitempty,gte=0,lte=100000000"`
	WithDriverDailyRate *int64  `json:"with_driver_daily_rate" binding:"omitempty,gte=0,lte=100000000"`
	Description         *string `json:"description" binding:"omitempty,max=2000"`
	Status              *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

type UpdateCarInput struct {
	PlateNumber         *string `json:"plate_number" binding:"omitempty,min=1,max=15"`
	Brand               *string `json:"brand" binding:"omitempty,min=1,max=60"`
	Model               *string `json:"model" binding:"omitempty,min=1,max=60"`
	Year                *int    `json:"year" binding:"omitempty,gte=1990,lte=2100"`
	Category            *string `json:"category" binding:"omitempty,oneof=city sedan suv mpv luxury"`
	Transmission        *string `json:"transmission" binding:"omitempty,oneof=manual automatic"`
	Seats               *int    `json:"seats" binding:"omitempty,gt=0,lte=20"`
	FuelType            *string `json:"fuel_type" binding:"omitempty,oneof=petrol diesel electric hybrid"`
	DailyRate           *int64  `json:"daily_rate" binding:"omitempty,gte=0,lte=100000000"`
	DriverDailyFee      *int64  `json:"driver_daily_fee" binding:"omitempty,gte=0,lte=100000000"`
	WithDriverDailyRate *int64  `json:"with_driver_daily_rate" binding:"omitempty,gte=0,lte=100000000"`
	Description         *string `json:"description" binding:"omitempty,max=2000"`
	Status              *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

type PhotoInput struct {
	URL      string `json:"url" binding:"required,url,max=2048"`
	Position *int   `json:"position" binding:"omitempty,gte=0,lte=1000"`
}

type CreateDriverInput struct {
	FullName         string  `json:"full_name" binding:"required,max=100"`
	Phone            string  `json:"phone" binding:"required,max=20"`
	LicenseNumber    string  `json:"license_number" binding:"required,max=30"`
	KtpNumber        *string `json:"ktp_number" binding:"omitempty,max=20"`
	Email            *string `json:"email" binding:"omitempty,max=100"`
	Phone2           *string `json:"phone2" binding:"omitempty,max=20"`
	Address          *string `json:"address" binding:"omitempty,max=300"`
	BirthDate        *string `json:"birth_date" binding:"omitempty,datetime=2006-01-02"`
	LicenseClass     *string `json:"license_class" binding:"omitempty,max=20"`
	LicenseExpiresOn *string `json:"license_expires_on" binding:"omitempty,datetime=2006-01-02"`
	EmergencyName    *string `json:"emergency_name" binding:"omitempty,max=100"`
	EmergencyPhone   *string `json:"emergency_phone" binding:"omitempty,max=20"`
	Notes            *string `json:"notes" binding:"omitempty,max=1000"`
	DailyWage        *int64  `json:"daily_wage" binding:"omitempty,gte=0,lte=10000000"`
}

type UpdateDriverInput struct {
	FullName         *string `json:"full_name" binding:"omitempty,min=1,max=100"`
	Phone            *string `json:"phone" binding:"omitempty,min=1,max=20"`
	LicenseNumber    *string `json:"license_number" binding:"omitempty,min=1,max=30"`
	Status           *string `json:"status" binding:"omitempty,oneof=active inactive"`
	KtpNumber        *string `json:"ktp_number" binding:"omitempty,max=20"`
	Email            *string `json:"email" binding:"omitempty,max=100"`
	Phone2           *string `json:"phone2" binding:"omitempty,max=20"`
	Address          *string `json:"address" binding:"omitempty,max=300"`
	BirthDate        *string `json:"birth_date" binding:"omitempty,datetime=2006-01-02"`
	LicenseClass     *string `json:"license_class" binding:"omitempty,max=20"`
	LicenseExpiresOn *string `json:"license_expires_on" binding:"omitempty,datetime=2006-01-02"`
	EmergencyName    *string `json:"emergency_name" binding:"omitempty,max=100"`
	EmergencyPhone   *string `json:"emergency_phone" binding:"omitempty,max=20"`
	Notes            *string `json:"notes" binding:"omitempty,max=1000"`
	DailyWage        *int64  `json:"daily_wage" binding:"omitempty,gte=0,lte=10000000"`
}

type BlockInput struct {
	StartDate string  `json:"start_date" binding:"required,datetime=2006-01-02"`
	EndDate   string  `json:"end_date" binding:"required,datetime=2006-01-02"`
	Reason    *string `json:"reason" binding:"omitempty,max=500"`
}

type Service struct {
	repo    *Repository
	storage Storage
	private PrivateStorage
}

var (
	errPlateTaken   = platform.NewError(http.StatusConflict, "plate_taken", "The plate number is already registered")
	errLicenseTaken = platform.NewError(http.StatusConflict, "license_taken", "The license number is already registered")
	errKtpTaken     = platform.NewError(http.StatusConflict, "ktp_taken", "The KTP number is already registered")
	errOverlap      = platform.NewError(http.StatusConflict, "block_overlap", "The date range overlaps another block")
	nonSlugChars    = regexp.MustCompile(`[^a-z0-9]+`)
)

func NewService(repo *Repository, storage Storage) *Service {
	return &Service{repo: repo, storage: storage}
}

func (s *Service) ListCars(ctx context.Context, query CarListQuery) ([]Car, int, error) {
	cars, total, err := s.repo.ListCars(ctx, CarFilter{
		Status: query.Status, Category: query.Category, Query: blankToNil(query.Query),
		Limit: query.PerPage, Offset: (query.Page - 1) * query.PerPage,
	})
	return cars, total, mapError(err)
}

func (s *Service) GetCar(ctx context.Context, id string) (CarDetail, error) {
	detail, err := s.repo.FindCar(ctx, id)
	return detail, mapError(err)
}

func (s *Service) CreateCar(ctx context.Context, input CreateCarInput) (Car, error) {
	plate := normalizePlate(input.PlateNumber)
	if plate == "" {
		return Car{}, platform.InvalidRequest(gin.H{"plate_number": "required"})
	}
	brand, model := strings.TrimSpace(input.Brand), strings.TrimSpace(input.Model)
	if brand == "" || model == "" {
		return Car{}, platform.InvalidRequest(gin.H{"brand": "required"})
	}
	car, err := s.repo.CreateCar(ctx, slugify(brand, model, input.Year), CarFields{
		PlateNumber: &plate, Brand: &brand, Model: &model, Year: &input.Year, Category: &input.Category,
		Transmission: &input.Transmission, Seats: &input.Seats, FuelType: &input.FuelType,
		DailyRate: input.DailyRate, DriverDailyFee: input.DriverDailyFee, WithDriverDailyRate: input.WithDriverDailyRate,
		Description: input.Description, Status: input.Status,
	})
	return car, mapError(err)
}

func (s *Service) UpdateCar(ctx context.Context, id string, input UpdateCarInput) (Car, error) {
	fields := CarFields{
		Brand: trimmed(input.Brand), Model: trimmed(input.Model), Year: input.Year, Category: input.Category,
		Transmission: input.Transmission, Seats: input.Seats, FuelType: input.FuelType,
		DailyRate: input.DailyRate, DriverDailyFee: input.DriverDailyFee, WithDriverDailyRate: input.WithDriverDailyRate,
		Description: input.Description, Status: input.Status,
	}
	if input.PlateNumber != nil {
		plate := normalizePlate(*input.PlateNumber)
		if plate == "" {
			return Car{}, platform.InvalidRequest(gin.H{"plate_number": "min"})
		}
		fields.PlateNumber = &plate
	}
	if blankField(fields.Brand, input.Brand) || blankField(fields.Model, input.Model) {
		return Car{}, platform.InvalidRequest(gin.H{"body": "brand and model must not be blank"})
	}
	if fields == (CarFields{}) {
		return Car{}, platform.InvalidRequest(gin.H{"body": "no fields to update"})
	}
	car, err := s.repo.UpdateCar(ctx, id, fields)
	return car, mapError(err)
}

func (s *Service) AddPhoto(ctx context.Context, carID string, input PhotoInput) (Photo, error) {
	if !strings.HasPrefix(input.URL, "http://") && !strings.HasPrefix(input.URL, "https://") {
		return Photo{}, platform.InvalidRequest(gin.H{"url": "must be an http or https URL"})
	}
	photo, err := s.repo.AddPhoto(ctx, carID, input.URL, input.Position)
	return photo, mapError(err)
}

func (s *Service) DeletePhoto(ctx context.Context, carID, photoID string) error {
	photoURL, err := s.repo.DeletePhoto(ctx, carID, photoID)
	if err != nil {
		return mapError(err)
	}
	s.removeStoredObject(ctx, photoURL)
	return nil
}

func (s *Service) ListDrivers(ctx context.Context, query DriverListQuery) ([]Driver, int, error) {
	drivers, total, err := s.repo.ListDrivers(ctx, DriverFilter{
		Status: query.Status, Query: blankToNil(query.Query),
		Limit: query.PerPage, Offset: (query.Page - 1) * query.PerPage,
	})
	return drivers, total, mapError(err)
}

func (s *Service) CreateDriver(ctx context.Context, input CreateDriverInput) (Driver, error) {
	name, phone, license := strings.TrimSpace(input.FullName), strings.TrimSpace(input.Phone), normalizeLicense(input.LicenseNumber)
	if name == "" || phone == "" || license == "" {
		return Driver{}, platform.InvalidRequest(gin.H{"body": "fields must not be blank"})
	}
	fields := DriverFields{
		FullName: &name, Phone: &phone, LicenseNumber: &license,
		KtpNumber: blankToNil(input.KtpNumber), Email: blankToNil(input.Email), Phone2: blankToNil(input.Phone2),
		Address: blankToNil(input.Address), BirthDate: blankToNil(input.BirthDate), LicenseClass: blankToNil(input.LicenseClass),
		LicenseExpiresOn: blankToNil(input.LicenseExpiresOn), EmergencyName: blankToNil(input.EmergencyName),
		EmergencyPhone: blankToNil(input.EmergencyPhone), Notes: blankToNil(input.Notes), DailyWage: input.DailyWage,
	}
	if err := validateDriverFields(fields, time.Now()); err != nil {
		return Driver{}, err
	}
	driver, err := s.repo.CreateDriver(ctx, fields)
	return driver, mapError(err)
}

func (s *Service) UpdateDriver(ctx context.Context, id string, input UpdateDriverInput) (Driver, error) {
	fields := DriverFields{
		FullName: trimmed(input.FullName), Phone: trimmed(input.Phone), Status: input.Status,
		KtpNumber: trimmed(input.KtpNumber), Email: trimmed(input.Email), Phone2: trimmed(input.Phone2),
		Address: trimmed(input.Address), BirthDate: trimmed(input.BirthDate), LicenseClass: trimmed(input.LicenseClass),
		LicenseExpiresOn: trimmed(input.LicenseExpiresOn), EmergencyName: trimmed(input.EmergencyName),
		EmergencyPhone: trimmed(input.EmergencyPhone), Notes: trimmed(input.Notes), DailyWage: input.DailyWage,
	}
	if input.LicenseNumber != nil {
		license := normalizeLicense(*input.LicenseNumber)
		fields.LicenseNumber = &license
	}
	if blankField(fields.FullName, input.FullName) || blankField(fields.Phone, input.Phone) ||
		(fields.LicenseNumber != nil && *fields.LicenseNumber == "") {
		return Driver{}, platform.InvalidRequest(gin.H{"body": "fields must not be blank"})
	}
	for field, value := range map[string]*string{"ktp_number": fields.KtpNumber, "license_class": fields.LicenseClass, "license_expires_on": fields.LicenseExpiresOn} {
		if value != nil && *value == "" {
			return Driver{}, platform.InvalidRequest(gin.H{field: "cannot be cleared"})
		}
	}
	if fields == (DriverFields{}) {
		return Driver{}, platform.InvalidRequest(gin.H{"body": "no fields to update"})
	}
	if err := validateDriverFields(fields, time.Now()); err != nil {
		return Driver{}, err
	}
	driver, err := s.repo.UpdateDriver(ctx, id, fields)
	return driver, mapError(err)
}

func (s *Service) ListMaintenance(ctx context.Context, carID string) ([]Block, error) {
	blocks, err := s.repo.ListMaintenance(ctx, carID)
	return blocks, mapError(err)
}

func (s *Service) CreateMaintenance(ctx context.Context, carID string, input BlockInput) (Block, error) {
	start, end, err := parseBlockRange(input)
	if err != nil {
		return Block{}, err
	}
	block, err := s.repo.CreateMaintenance(ctx, carID, start, end, blankToNil(input.Reason))
	return block, mapBlockError(err, "car_unavailable", "The car has active bookings in this range")
}

func (s *Service) DeleteMaintenance(ctx context.Context, carID, blockID string) error {
	return mapError(s.repo.DeleteMaintenance(ctx, carID, blockID))
}

func (s *Service) ListDriverBlocks(ctx context.Context, driverID string) ([]Block, error) {
	blocks, err := s.repo.ListDriverBlocks(ctx, driverID)
	return blocks, mapError(err)
}

func (s *Service) CreateDriverBlock(ctx context.Context, driverID string, input BlockInput) (Block, error) {
	start, end, err := parseBlockRange(input)
	if err != nil {
		return Block{}, err
	}
	block, err := s.repo.CreateDriverBlock(ctx, driverID, start, end, blankToNil(input.Reason))
	return block, mapBlockError(err, "driver_unavailable", "The driver has active bookings in this range")
}

func (s *Service) DeleteDriverBlock(ctx context.Context, driverID, blockID string) error {
	return mapError(s.repo.DeleteDriverBlock(ctx, driverID, blockID))
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return platform.ErrNotFound
	case errors.Is(err, ErrPlateTaken):
		return errPlateTaken
	case errors.Is(err, ErrLicenseTaken):
		return errLicenseTaken
	case errors.Is(err, ErrKtpTaken):
		return errKtpTaken
	case errors.Is(err, ErrOverlap):
		return errOverlap
	}
	return err
}

func mapBlockError(err error, code, message string) error {
	var conflict *BookingConflict
	if errors.As(err, &conflict) {
		appErr := platform.NewError(http.StatusConflict, code, message)
		appErr.Details = gin.H{"bookings": conflict.Codes}
		return appErr
	}
	return mapError(err)
}

func parseBlockRange(input BlockInput) (time.Time, time.Time, error) {
	start, err := time.Parse(time.DateOnly, input.StartDate)
	if err != nil {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"start_date": "must be a date in YYYY-MM-DD format"})
	}
	end, err := time.Parse(time.DateOnly, input.EndDate)
	if err != nil {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"end_date": "must be a date in YYYY-MM-DD format"})
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"end_date": "must be after start_date"})
	}
	if end.Sub(start) > maxBlockDays*24*time.Hour {
		return time.Time{}, time.Time{}, platform.InvalidRequest(gin.H{"end_date": "range is limited to 366 days"})
	}
	return start, end, nil
}

func slugify(brand, model string, year int) string {
	slug := strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(brand+" "+model+" "+strconv.Itoa(year)), "-"), "-")
	if slug == "" {
		return "car"
	}
	return slug
}

func normalizePlate(plate string) string {
	return strings.Join(strings.Fields(strings.ToUpper(plate)), " ")
}

func normalizeLicense(license string) string {
	return strings.ToUpper(strings.TrimSpace(license))
}

func blankToNil(text *string) *string {
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil
	}
	trimmedText := strings.TrimSpace(*text)
	return &trimmedText
}

func trimmed(text *string) *string {
	if text == nil {
		return nil
	}
	value := strings.TrimSpace(*text)
	return &value
}

func blankField(trimmedValue, original *string) bool {
	return original != nil && trimmedValue != nil && *trimmedValue == ""
}

const (
	maxPhotoBytes          = 5 << 20
	maxPhotoPosition       = 1000
	multipartOverheadBytes = 1 << 20
	storageTimeout         = 20 * time.Second
)

var (
	errStorageUnavailable = platform.NewError(http.StatusServiceUnavailable, "storage_unavailable", "File storage is not configured")
	errStorageFailed      = platform.NewError(http.StatusBadGateway, "storage_error", "The file storage did not accept the upload")
	errFileTooLarge       = platform.NewError(http.StatusRequestEntityTooLarge, "file_too_large", "The image must be 5 MB or smaller")
	imageExtensions       = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}
)

func (s *Service) UploadPhoto(ctx context.Context, carID string, data []byte, position *int) (Photo, error) {
	if s.storage == nil {
		return Photo{}, errStorageUnavailable
	}
	if position != nil && (*position < 0 || *position > maxPhotoPosition) {
		return Photo{}, platform.InvalidRequest(gin.H{"position": "must be between 0 and 1000"})
	}
	if len(data) == 0 {
		return Photo{}, platform.InvalidRequest(gin.H{"file": "required"})
	}
	if len(data) > maxPhotoBytes {
		return Photo{}, errFileTooLarge
	}
	contentType := http.DetectContentType(data)
	extension, allowed := imageExtensions[contentType]
	if !allowed {
		return Photo{}, platform.InvalidRequest(gin.H{"file": "must be a JPEG, PNG or WebP image"})
	}
	if _, err := s.repo.FindCar(ctx, carID); err != nil {
		return Photo{}, mapError(err)
	}

	suffix := make([]byte, 12)
	if _, err := rand.Read(suffix); err != nil {
		return Photo{}, err
	}
	objectPath := fmt.Sprintf("cars/%s/%s.%s", carID, hex.EncodeToString(suffix), extension)
	publicURL, err := s.storage.Upload(ctx, objectPath, contentType, data)
	if err != nil {
		log.Printf("upload photo for car %s: %v", carID, err)
		return Photo{}, errStorageFailed
	}

	photo, err := s.repo.AddPhoto(ctx, carID, publicURL, position)
	if err != nil {
		s.removeStoredObject(ctx, publicURL)
		return Photo{}, mapError(err)
	}
	return photo, nil
}

func (s *Service) removeStoredObject(ctx context.Context, photoURL string) {
	if s.storage == nil {
		return
	}
	objectPath, ours := s.storage.ObjectPath(photoURL)
	if !ours {
		return
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageTimeout)
	defer cancel()
	if err := s.storage.Delete(detached, objectPath); err != nil {
		log.Printf("delete stored object %s: %v", objectPath, err)
	}
}

func (s *Service) CarIDBySlug(ctx context.Context, slug string) (string, error) {
	id, err := s.repo.CarIDBySlug(ctx, slug)
	return id, mapError(err)
}

var errCarUsed = platform.NewError(http.StatusConflict, "car_used", "Bookings used this car, so it cannot be deleted. Switch it off instead")

type DeleteCarsResult struct {
	Deleted []string `json:"deleted"`
	Skipped []string `json:"skipped"`
}

func (s *Service) DeleteCars(ctx context.Context, ids []string) (DeleteCarsResult, error) {
	deleted, urls, err := s.repo.DeleteCars(ctx, ids)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return DeleteCarsResult{}, errCarUsed
		}
		return DeleteCarsResult{}, mapError(err)
	}
	for _, photoURL := range urls {
		s.removeStoredObject(ctx, photoURL)
	}
	gone := map[string]bool{}
	for _, id := range deleted {
		gone[id] = true
	}
	result := DeleteCarsResult{Deleted: []string{}, Skipped: []string{}}
	for _, id := range ids {
		if gone[id] {
			result.Deleted = append(result.Deleted, id)
		} else {
			result.Skipped = append(result.Skipped, id)
		}
	}
	return result, nil
}

func (s *Service) DeleteCar(ctx context.Context, id string) error {
	result, err := s.DeleteCars(ctx, []string{id})
	if err != nil {
		return err
	}
	if len(result.Deleted) == 1 {
		return nil
	}
	exists, err := s.repo.CarExists(ctx, id)
	if err != nil {
		return mapError(err)
	}
	if !exists {
		return platform.ErrNotFound
	}
	return errCarUsed
}

func (s *Service) GetDriver(ctx context.Context, id string) (Driver, error) {
	driver, err := s.repo.GetDriver(ctx, id)
	return driver, mapError(err)
}

var (
	errDriverUsed         = platform.NewError(http.StatusConflict, "driver_used", "Bookings used this driver, so they cannot be deleted. Switch them off instead")
	errNoDocument         = platform.NewError(http.StatusNotFound, "document_missing", "No file has been uploaded yet")
	ktpPattern            = regexp.MustCompile(`^\d{16}$`)
	emailPattern          = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	phonePattern          = regexp.MustCompile(`^[0-9+() -]{5,20}$`)
	licenseClasses        = map[string]bool{"A": true, "A Umum": true, "B1": true, "B1 Umum": true, "B2": true, "B2 Umum": true}
	driverDocumentKinds   = map[string]bool{"license": true, "ktp": true}
	driverDocumentContent = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}
)

type PrivateStorage interface {
	Upload(ctx context.Context, objectPath, contentType string, data []byte) (string, error)
	Download(ctx context.Context, objectPath string) ([]byte, string, error)
	Delete(ctx context.Context, objectPath string) error
}

func (s *Service) WithPrivateStorage(private PrivateStorage) *Service {
	s.private = private
	return s
}

func validateDriverFields(fields DriverFields, now time.Time) error {
	problems := gin.H{}
	check := func(name string, value *string, valid func(string) bool, message string) {
		if value != nil && *value != "" && !valid(*value) {
			problems[name] = message
		}
	}
	check("ktp_number", fields.KtpNumber, ktpPattern.MatchString, "must be 16 digits")
	check("email", fields.Email, emailPattern.MatchString, "must be an email address")
	check("phone2", fields.Phone2, phonePattern.MatchString, "must be a phone number")
	check("emergency_phone", fields.EmergencyPhone, phonePattern.MatchString, "must be a phone number")
	check("license_class", fields.LicenseClass, func(value string) bool { return licenseClasses[value] }, "must be A, A Umum, B1, B1 Umum, B2 or B2 Umum")
	check("license_expires_on", fields.LicenseExpiresOn, func(value string) bool {
		day, err := time.Parse(time.DateOnly, value)
		return err == nil && !day.Before(now.UTC().Truncate(24*time.Hour))
	}, "the license has expired")
	check("birth_date", fields.BirthDate, func(value string) bool {
		day, err := time.Parse(time.DateOnly, value)
		return err == nil && day.Before(now.UTC())
	}, "must be a date in the past")
	if len(problems) > 0 {
		return platform.InvalidRequest(problems)
	}
	return nil
}

func (s *Service) DeleteDrivers(ctx context.Context, ids []string) (DeleteCarsResult, error) {
	deleted, paths, err := s.repo.DeleteDrivers(ctx, ids)
	if err != nil {
		return DeleteCarsResult{}, mapError(err)
	}
	for _, path := range paths {
		s.removePrivateObject(ctx, path)
	}
	gone := map[string]bool{}
	for _, id := range deleted {
		gone[id] = true
	}
	result := DeleteCarsResult{Deleted: []string{}, Skipped: []string{}}
	for _, id := range ids {
		if gone[id] {
			result.Deleted = append(result.Deleted, id)
		} else {
			result.Skipped = append(result.Skipped, id)
		}
	}
	return result, nil
}

func (s *Service) DeleteDriver(ctx context.Context, id string) error {
	result, err := s.DeleteDrivers(ctx, []string{id})
	if err != nil {
		return err
	}
	if len(result.Deleted) == 1 {
		return nil
	}
	exists, err := s.repo.DriverExists(ctx, id)
	if err != nil {
		return mapError(err)
	}
	if !exists {
		return platform.ErrNotFound
	}
	return errDriverUsed
}

func (s *Service) UploadDriverDocument(ctx context.Context, id, kind string, data []byte) (Driver, error) {
	if !driverDocumentKinds[kind] {
		return Driver{}, platform.ErrNotFound
	}
	if s.private == nil {
		return Driver{}, errStorageUnavailable
	}
	if len(data) == 0 {
		return Driver{}, platform.InvalidRequest(gin.H{"file": "required"})
	}
	if len(data) > maxPhotoBytes {
		return Driver{}, errFileTooLarge
	}
	contentType := http.DetectContentType(data)
	extension, allowed := driverDocumentContent[contentType]
	if !allowed {
		return Driver{}, platform.InvalidRequest(gin.H{"file": "must be a JPEG, PNG or WebP image"})
	}
	exists, err := s.repo.DriverExists(ctx, id)
	if err != nil {
		return Driver{}, mapError(err)
	}
	if !exists {
		return Driver{}, platform.ErrNotFound
	}
	suffix := make([]byte, 12)
	if _, err := rand.Read(suffix); err != nil {
		return Driver{}, err
	}
	objectPath := fmt.Sprintf("drivers/%s/%s-%s.%s", id, kind, hex.EncodeToString(suffix), extension)
	if _, err := s.private.Upload(ctx, objectPath, contentType, data); err != nil {
		log.Printf("upload %s document for driver %s: %v", kind, id, err)
		return Driver{}, errStorageFailed
	}
	driver, previous, err := s.repo.SetDriverDocument(ctx, id, kind, objectPath)
	if err != nil {
		s.removePrivateObject(ctx, objectPath)
		return Driver{}, mapError(err)
	}
	if previous != nil {
		s.removePrivateObject(ctx, *previous)
	}
	return driver, nil
}

func (s *Service) DriverDocument(ctx context.Context, id, kind string) ([]byte, string, error) {
	if !driverDocumentKinds[kind] {
		return nil, "", platform.ErrNotFound
	}
	path, err := s.repo.DriverDocumentPath(ctx, id, kind)
	if err != nil {
		return nil, "", mapError(err)
	}
	if path == nil {
		return nil, "", errNoDocument
	}
	if s.private == nil {
		return nil, "", errStorageUnavailable
	}
	data, contentType, err := s.private.Download(ctx, *path)
	if err != nil {
		log.Printf("download %s document for driver %s: %v", kind, id, err)
		return nil, "", errStorageFailed
	}
	return data, contentType, nil
}

func (s *Service) removePrivateObject(ctx context.Context, objectPath string) {
	if s.private == nil {
		return
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageTimeout)
	defer cancel()
	if err := s.private.Delete(detached, objectPath); err != nil {
		log.Printf("delete stored object %s: %v", objectPath, err)
	}
}
