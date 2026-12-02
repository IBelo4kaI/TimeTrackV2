-- Keep the legacy enum value readable during a rolling deployment.
UPDATE timesheet_months
SET status = 'pending', updated_at = updated_at
WHERE status = 'needs_review';
