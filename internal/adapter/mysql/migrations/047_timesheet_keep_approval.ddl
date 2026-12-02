ALTER TABLE timesheet_months
  DROP CHECK chk_timesheet_approved,
  ADD CONSTRAINT chk_timesheet_approved_revision CHECK (
    status <> 'approved' OR (
      approved_revision IS NOT NULL AND approved_revision <= revision
      AND approved_by IS NOT NULL AND approved_by <> '' AND approved_at IS NOT NULL
    )
  );

-- Restore only approvals invalidated exclusively by audited manager/admin edits.
UPDATE timesheet_months AS m
SET status = 'approved', updated_at = updated_at
WHERE status IN ('pending', 'needs_review')
  AND approved_revision IS NOT NULL AND revision > approved_revision
  AND approved_by IS NOT NULL AND approved_by <> '' AND approved_at IS NOT NULL
  AND EXISTS (
    SELECT 1 FROM time_entry_history h
    WHERE h.user_id = m.user_id AND YEAR(h.entry_date) = m.year AND MONTH(h.entry_date) = m.month
      AND h.month_revision > m.approved_revision
  )
  AND NOT EXISTS (
    SELECT 1 FROM time_entry_history h
    WHERE h.user_id = m.user_id AND YEAR(h.entry_date) = m.year AND MONTH(h.entry_date) = m.month
      AND h.month_revision > m.approved_revision AND h.actor_type NOT IN ('manager', 'admin')
  );
