package timesheetreminder

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"timetrack/internal/adapter/reference"

	"github.com/google/uuid"
	repo "timetrack/internal/adapter/mysql/sqlc"
)

const approvalEntityType = "timesheet_approval"

type ApprovalResult struct {
	UserID   string `json:"userId"`
	Year     int    `json:"year"`
	Month    int    `json:"month"`
	Pending  int    `json:"pending"`
	Notified bool   `json:"notified"`
	Error    string `json:"error,omitempty"`
}

func (s *Service) RunApprovalNow(ctx context.Context, session string) ([]ApprovalResult, error) {
	return s.checkApprovalReminders(ctx, time.Now().UTC(), session)
}

func (s *Service) runApprovalReminder(ctx context.Context, now time.Time) {
	now = now.UTC()
	if now.Day() > 3 {
		return
	}
	if _, err := s.checkApprovalReminders(ctx, now, s.serviceSession); err != nil {
		s.logger.Error("timesheet approval reminder: check failed", "err", err)
	}
}

func (s *Service) pendingApprovals(ctx context.Context, userID string, exempt map[string]bool, year, month int, session string) (int, error) {
	members, err := s.departmentScope.Members(ctx, userID, session)
	if err != nil {
		return 0, err
	}
	count := 0
	for id := range members {
		if exempt[id] {
			continue
		}
		state, err := s.repo.GetTimesheetMonth(ctx, repo.GetTimesheetMonthParams{UserID: id, Year: int16(year), Month: int8(month)})
		if errors.Is(err, sql.ErrNoRows) {
			count++
			continue
		}
		if err != nil {
			return 0, err
		}
		switch state.Status {
		case repo.TimesheetMonthsStatusPending, repo.TimesheetMonthsStatusNeedsReview:
			count++
		case repo.TimesheetMonthsStatusApproved:
		default:
			return 0, fmt.Errorf("invalid timesheet status")
		}
	}
	return count, nil
}

func (s *Service) checkApprovalReminders(ctx context.Context, now time.Time, session string) ([]ApprovalResult, error) {
	if s.departmentScope == nil || strings.TrimSpace(session) == "" {
		return nil, reference.ErrUnavailable
	}
	assignments, err := s.repo.ListDepartmentManagers(ctx)
	if err != nil {
		return nil, err
	}
	previous := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
	period := previous.Format("2006-01")
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	title := "Подтвердите табели сотрудников отдела"
	body := fmt.Sprintf("Проверьте и подтвердите табели сотрудников ваших отделов за %s %d.", monthNames[int(previous.Month())-1], previous.Year())
	link := fmt.Sprintf("%s/report?year=%d&month=%d", s.frontendURL, previous.Year(), previous.Month())
	exempt := make(map[string]bool)
	for _, assignment := range assignments {
		exempt[assignment.UserID] = true
	}
	results := make([]ApprovalResult, 0)
	seen := make(map[string]bool)
	for _, assignment := range assignments {
		userID := assignment.UserID
		if strings.TrimSpace(userID) == "" || seen[userID] {
			continue
		}
		seen[userID] = true
		pending, err := s.pendingApprovals(ctx, userID, exempt, previous.Year(), int(previous.Month()), session)
		if errors.Is(err, reference.ErrUnavailable) {
			return results, err
		}
		result := ApprovalResult{UserID: userID, Year: previous.Year(), Month: int(previous.Month()), Pending: pending}
		results = append(results, result)
		row := &results[len(results)-1]
		if err != nil {
			row.Error = "Не удалось проверить доступных сотрудников и их табели"
			s.logger.Error("timesheet approval reminder: scope or status check failed", "err", err)
			continue
		}
		if pending == 0 {
			continue
		}
		entType := sql.NullString{String: approvalEntityType, Valid: true}
		entID := sql.NullString{String: period, Valid: true}
		count, err := s.repo.CountBlockingApprovalReminders(ctx, repo.CountBlockingApprovalRemindersParams{
			UserID: userID, EntityType: entType, EntityID: entID, DayStart: dayStart,
		})
		if err != nil {
			row.Error = "Не удалось проверить предыдущие уведомления"
			s.logger.Error("timesheet approval reminder: duplicate check failed", "err", err)
			continue
		}
		if count > 0 {
			continue
		}
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(approvalEntityType+":"+userID+":"+period+":"+dayStart.Format("2006-01-02"))).String()
		created, err := s.notificationService.CreateOnce(ctx, repo.CreateNotificationParams{
			ID: id, UserID: userID, Title: title, Message: body,
			Type:       repo.NullNotificationsType{NotificationsType: repo.NotificationsTypeWarn, Valid: true},
			EntityType: entType, EntityID: entID,
		})
		if err != nil {
			row.Error = "Не удалось создать уведомление"
			s.logger.Error("timesheet approval reminder: creation failed", "err", err)
			continue
		}
		row.Notified = created
		if created {
			s.vkService.Notify(ctx, userID, title+": "+body, link)
		}
	}
	return results, nil
}
