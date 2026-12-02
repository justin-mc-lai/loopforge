package repo

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// ---------- Issues ----------

// IssueAnalyticsViews loads the columns analytics needs without hydrating the
// full issue payload (clarification, comments, and delivery lock blobs).
func (r *IssuesRepo) IssueAnalyticsViews() []domain.Issue {
	type liteRow struct {
		ID                     string    `gorm:"column:id"`
		ProjectID              string    `gorm:"column:project_id"`
		Title                  string    `gorm:"column:title"`
		Status                 string    `gorm:"column:status"`
		Kind                   string    `gorm:"column:kind"`
		Source                 string    `gorm:"column:source"`
		WorkflowID             string    `gorm:"column:workflow_id"`
		AssigneeUserID         *int64    `gorm:"column:assignee_user_id"`
		ExternalID             string    `gorm:"column:external_id"`
		ExternalURL            string    `gorm:"column:external_url"`
		TapdID                 string    `gorm:"column:tapd_id"`
		ClarificationStartedAt string    `gorm:"column:clarification_started_at"`
		DeliveryState          string    `gorm:"column:delivery_state"`
		CreatedAt              time.Time `gorm:"column:created_at"`
		DeliveryMRURL          string    `gorm:"column:delivery_mr_url"`
		DeliveryMRState        string    `gorm:"column:delivery_mr_state"`
		DeliveryMRs            string    `gorm:"column:delivery_mrs"`
	}
	var rows []liteRow
	if err := r.DB.Table("issues").Select(
		"id", "project_id", "title", "status", "kind", "source", "workflow_id", "assignee_user_id", "external_id", "created_at",
		r.sqlPayloadJSONText("externalRef.externalUrl")+" AS external_url",
		r.sqlPayloadJSONText("tapdId")+" AS tapd_id",
		r.sqlPayloadJSONText("clarification.startedAt")+" AS clarification_started_at",
		r.sqlPayloadJSONText("deliveryState")+" AS delivery_state",
		r.sqlPayloadJSONText("deliveryMrUrl")+" AS delivery_mr_url",
		r.sqlPayloadJSONText("deliveryMrState")+" AS delivery_mr_state",
		r.sqlPayloadJSONText("deliveryMrs")+" AS delivery_mrs",
	).Find(&rows).Error; err != nil {
		return []domain.Issue{}
	}
	out := make([]domain.Issue, 0, len(rows))
	for _, row := range rows {
		issue := domain.Issue{
			ID:              row.ID,
			ProjectID:       row.ProjectID,
			Title:           row.Title,
			Status:          row.Status,
			Kind:            row.Kind,
			Source:          row.Source,
			TapdID:          strings.TrimSpace(row.TapdID),
			WorkflowID:      row.WorkflowID,
			DeliveryState:   strings.TrimSpace(row.DeliveryState),
			DeliveryMRURL:   strings.TrimSpace(row.DeliveryMRURL),
			DeliveryMRState: strings.TrimSpace(row.DeliveryMRState),
			CreatedAt:       row.CreatedAt,
		}
		if row.DeliveryMRs != "" {
			_ = jsonUnmarshal([]byte(row.DeliveryMRs), &issue.DeliveryMRs)
		}
		if started, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(row.ClarificationStartedAt)); err == nil {
			issue.Clarification.StartedAt = started
		}
		if row.AssigneeUserID != nil {
			issue.AssigneeUserID = *row.AssigneeUserID
		}
		extID := strings.TrimSpace(row.ExternalID)
		extURL := strings.TrimSpace(row.ExternalURL)
		if extID != "" || extURL != "" {
			issue.ExternalRef = &domain.ExternalRef{Source: issue.Source, ExternalID: extID, ExternalURL: extURL}
		}
		out = append(out, issue)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (r *IssuesRepo) Issues() []domain.Issue {
	var rows []issueRow
	if err := r.DB.Find(&rows).Error; err != nil {
		return []domain.Issue{}
	}
	return issuesFromRows(rows)
}

// IssuesWithSourceSnapshotsStrict is the bulk read that reports a decode
// failure instead of silently returning a row without its snapshot.
func (r *IssuesRepo) IssuesWithSourceSnapshotsStrict() ([]domain.Issue, error) {
	out := r.Issues()
	ids := make([]string, 0, len(out))
	for i := range out {
		ids = append(ids, out[i].ID)
	}
	snapshots, err := r.SourceSnapshotsFor(ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].SourceSnapshot = snapshots[out[i].ID]
	}
	return out, nil
}

// IssuesWithSourceSnapshots is the legacy bulk helper. Prefer
// IssuesWithSourceSnapshotsStrict or SourceSnapshotsFor on a read path: this
// form falls back to the lean list when a snapshot cannot be decoded.
func (r *IssuesRepo) IssuesWithSourceSnapshots() []domain.Issue {
	out, err := r.IssuesWithSourceSnapshotsStrict()
	if err != nil {
		return r.Issues()
	}
	return out
}

func issuesFromRows(rows []issueRow) []domain.Issue {
	out := make([]domain.Issue, 0, len(rows))
	for _, row := range rows {
		var issue domain.Issue
		if jsonUnmarshal(row.Payload, &issue) != nil {
			continue
		}
		if row.AssigneeUserID != nil {
			issue.AssigneeUserID = *row.AssigneeUserID
		} else {
			issue.AssigneeUserID = 0
		}
		out = append(out, issue)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProjectID == out[j].ProjectID {
			return out[i].Number > out[j].Number
		}
		return out[i].ProjectID < out[j].ProjectID
	})
	if len(out) == 0 {
		// 与 master 保持同一 wire 行为：空结果序列化为 null 而非 []。
		return nil
	}
	return out
}

func (r *IssuesRepo) Issue(id string) (domain.Issue, bool) {
	var row issueRow
	if err := r.DB.Where("id = ?", id).Take(&row).Error; err != nil {
		return domain.Issue{}, false
	}
	var issue domain.Issue
	if jsonUnmarshal(row.Payload, &issue) != nil {
		return domain.Issue{}, false
	}
	if row.AssigneeUserID != nil {
		issue.AssigneeUserID = *row.AssigneeUserID
	} else {
		issue.AssigneeUserID = 0
	}
	if snapshot, ok := r.SourceSnapshot(issue.ID); ok {
		issue.SourceSnapshot = snapshot
	}
	return issue, true
}

// preserveIssueDeliveryFields keeps local delivery metadata when a tracker
// sync writes an issue snapshot that omitted those fields (race with MR
// reconcile). Each field is preserved independently: an MR can be recorded
// before DeliveryState becomes merged, and that record is still local.
func preserveIssueDeliveryFields(v *domain.Issue, old domain.Issue) {
	if strings.TrimSpace(v.DeliveryState) == "" {
		v.DeliveryState = old.DeliveryState
	}
	if strings.TrimSpace(v.DeliveryMRURL) == "" {
		v.DeliveryMRURL = old.DeliveryMRURL
	}
	if strings.TrimSpace(v.DeliveryMRState) == "" {
		v.DeliveryMRState = old.DeliveryMRState
	}
	if len(v.DeliveryMRs) == 0 && (strings.TrimSpace(v.DeliveryMRURL) == "" || domain.SameGongfengMR(v.DeliveryMRURL, old.DeliveryMRURL)) {
		v.DeliveryMRs = old.DeliveryMRs
	}
	if v.DeliveryUpdatedAt.IsZero() {
		v.DeliveryUpdatedAt = old.DeliveryUpdatedAt
	}
}

// preserveLocalSyncFields keeps platform-owned choices when a tracker sync
// writes an issue the connector does not own. Repository selection, LOOP and
// playbook bindings, classification, priority and the tracker reference are
// local state; a sync that omits one must not wipe it.
func preserveLocalSyncFields(v *domain.Issue, old domain.Issue) {
	if strings.TrimSpace(v.RepositoryID) == "" {
		v.RepositoryID = old.RepositoryID
	}
	if len(v.RepositoryIDs) == 0 {
		v.RepositoryIDs = old.RepositoryIDs
	}
	if len(v.RepositoryBranches) == 0 {
		v.RepositoryBranches = old.RepositoryBranches
	}
	if strings.TrimSpace(v.BaseBranch) == "" {
		v.BaseBranch = old.BaseBranch
	}
	if strings.TrimSpace(v.WorkflowID) == "" {
		v.WorkflowID = old.WorkflowID
	}
	if strings.TrimSpace(v.PlaybookID) == "" {
		v.PlaybookID = old.PlaybookID
	}
	if len(v.SOPBindings) == 0 {
		v.SOPBindings = old.SOPBindings
	}
	if v.SpecBinding == nil {
		v.SpecBinding = old.SpecBinding
	}
	if strings.TrimSpace(v.Kind) == "" {
		v.Kind = old.Kind
	}
	if strings.TrimSpace(v.Priority) == "" {
		v.Priority = old.Priority
	}
	if v.ExternalRef == nil || *v.ExternalRef == (domain.ExternalRef{}) {
		v.ExternalRef = old.ExternalRef
	}
}

func (r *IssuesRepo) PutIssue(v domain.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.putIssueLocked(v)
}

// ReserveIssueDispatch holds the issue row lock through task reservation so
// dispatch and the final delete cannot both succeed.
func (r *IssuesRepo) ReserveIssueDispatch(task domain.Task) (domain.Task, bool, error) {
	var stored domain.Task
	var created bool
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		var issue issueRow
		err := r.locking(tx).Select("id").Where("id = ?", task.IssueID).Take(&issue).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrIssueNotFound
		}
		if err != nil {
			return err
		}
		stored, created, err = r.tasks.createTask(tx, task)
		return err
	})
	if err != nil {
		return domain.Task{}, false, err
	}
	return stored, created, nil
}

// PutSyncedIssue refreshes tracker data without changing an existing issue's
// local lifecycle. Reload under the write lock so an edit made after the
// tracker snapshot was read is preserved too.
func (r *IssuesRepo) PutSyncedIssue(v domain.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveIssueLocked(v, true, false)
}

// PatchIssue loads the current row, applies fn, and writes it back under the
// same lock as PutIssue so a clarification job cannot clobber a concurrent save.
func (r *IssuesRepo) PatchIssue(id string, fn func(*domain.Issue) error) (domain.Issue, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.Issue{}, errors.New("issue id is required")
	}
	if fn == nil {
		return domain.Issue{}, errors.New("patch function is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	issue, ok := r.Issue(id)
	if !ok {
		return domain.Issue{}, ErrIssueNotFound
	}
	if err := fn(&issue); err != nil {
		return issue, err
	}
	if err := r.saveIssueLocked(issue, false, true); err != nil {
		return issue, err
	}
	stored, ok := r.Issue(id)
	if ok {
		return stored, nil
	}
	return issue, nil
}

func (r *IssuesRepo) putIssueLocked(v domain.Issue) error {
	return r.saveIssueLocked(v, false, false)
}

func (r *IssuesRepo) saveIssueLocked(v domain.Issue, fromSync, existingOnly bool) error {
	v, err := r.prepareIssueForSave(v, fromSync, existingOnly)
	if err != nil {
		return err
	}
	if existingOnly {
		return r.DB.Transaction(func(tx *gorm.DB) error {
			result := tx.Model(&issueRow{}).Where("id = ?", v.ID).Updates(issueValues(v))
			if result.Error == nil && result.RowsAffected == 0 {
				return ErrIssueNotFound
			}
			if result.Error != nil {
				return result.Error
			}
			return r.putIssueSourceSnapshotTx(tx, v.ID, v.SourceSnapshot, false)
		})
	}
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := upsert(tx, "issues", issueValues(v)); err != nil {
			return err
		}
		if err := r.putIssueSourceSnapshotTx(tx, v.ID, v.SourceSnapshot, fromSync); err != nil {
			return err
		}
		if !fromSync || v.SourceSnapshot == nil {
			return nil
		}
		link, ok := domain.NewIssueSourceLink(v.ID, *v.SourceSnapshot, time.Now().UTC())
		if !ok {
			return errors.New("issue source snapshot identity is incomplete")
		}
		return r.putIssueSourceLinkTx(tx, link)
	})
}

func (r *IssuesRepo) prepareIssueForSave(v domain.Issue, fromSync, existingOnly bool) (domain.Issue, error) {
	now := time.Now().UTC()
	old, ok := r.Issue(v.ID)
	if existingOnly && !ok {
		return v, ErrIssueNotFound
	}
	if ok && !fromSync && v.SourceSnapshot == nil {
		// Issue() reports an unreadable stored snapshot as absent. On the
		// ordinary write path that nil would delete the snapshot row and leave
		// the link orphaned, so surface the read failure instead. The pair
		// lives and dies together; clearing is explicit: ClearIssueSource.
		if _, err := r.SourceSnapshotStrict(v.ID); err != nil {
			return v, err
		}
	}
	preserveStatus := fromSync && ok
	if ok {
		if preserveStatus {
			v.Status = old.Status
			v.CloseSource = old.CloseSource
			v.AutomationState = old.AutomationState
		}
		v.CreatedAt = old.CreatedAt
		if v.Number == 0 {
			v.Number = old.Number
		}
		if strings.TrimSpace(v.AutomationState) == "" {
			v.AutomationState = old.AutomationState
			// sopMode=sop lifts the no-LOOP choice, and with it the "ignored"
			// that choice set, as binding or running a LOOP from the page does.
			if old.WithoutSOP() && strings.EqualFold(strings.TrimSpace(v.SOPMode), domain.IssueSOPUse) && v.AutomationState == "ignored" {
				v.AutomationState = "eligible"
			}
		}
		if len(v.Operations) == 0 && len(old.Operations) > 0 {
			v.Operations = old.Operations
		}
		if strings.TrimSpace(v.ConversationSessionID) == "" {
			v.ConversationSessionID = old.ConversationSessionID
		}
		if strings.TrimSpace(v.SOPMode) == "" {
			v.SOPMode = old.SOPMode
		}
		if !old.Clarification.StartedAt.IsZero() && (v.Clarification.StartedAt.IsZero() || v.Clarification.StartedAt.After(old.Clarification.StartedAt)) {
			v.Clarification.StartedAt = old.Clarification.StartedAt
		}
		preserveIssueDeliveryFields(&v, old)
		if fromSync {
			// Platform-owned fields never come from a tracker snapshot. The
			// external people stay in SourceSnapshot; AssigneeUserID is the
			// local execution owner.
			v.AssigneeType = old.AssigneeType
			v.AssigneeID = old.AssigneeID
			v.AssigneeUserID = old.AssigneeUserID
			v.Clarification = old.Clarification
			preserveLocalSyncFields(&v, old)
			incomingSnapshot := v.SourceSnapshot
			if incomingSnapshot == nil {
				// A sync without a snapshot must not erase the stored one, and
				// a stored snapshot means the local description is a working
				// copy that only a changed source hash may replace.
				v.SourceSnapshot = old.SourceSnapshot
				if old.SourceSnapshot != nil {
					v.Description = old.Description
				}
			} else {
				snapshot, err := prepareSourceSnapshot(*incomingSnapshot, old.SourceSnapshot, now)
				if err != nil {
					return v, err
				}
				v.SourceSnapshot = &snapshot
				if !sourceDescriptionWasRead(snapshot) {
					// absent, unavailable and unsupported are not "the source
					// is empty"; they mean this sync could not read the body.
					// The local working copy must survive a failed detail read,
					// on the first snapshot as on every later one.
					v.Description = old.Description
				} else if old.SourceSnapshot != nil && snapshot.Description.ContentHash == old.SourceSnapshot.Description.ContentHash {
					// Same source body hash means the source did not change, so
					// any difference in Description is a local edit and wins.
					v.Description = old.Description
				}
			}
		} else if v.SourceSnapshot != nil {
			snapshot, err := prepareSourceSnapshot(*v.SourceSnapshot, old.SourceSnapshot, now)
			if err != nil {
				return v, err
			}
			v.SourceSnapshot = &snapshot
		} else {
			// An ordinary write that carries no snapshot (for example a
			// delivery reconciler reading the lean Issues() projection) must
			// not erase connector data. Clearing is explicit:
			// IssuesRepo.ClearIssueSource.
			v.SourceSnapshot = old.SourceSnapshot
		}
	} else {
		v.CreatedAt = now
		if v.SourceSnapshot != nil {
			// A first import is still a contract boundary: normalize the
			// identity and platform times, and reject an invalid snapshot
			// before any row is written.
			snapshot, err := prepareSourceSnapshot(*v.SourceSnapshot, nil, now)
			if err != nil {
				return v, err
			}
			v.SourceSnapshot = &snapshot
		}
		if v.Number == 0 {
			v.Number = 1
			var maxNumber sql.NullInt64
			if err := r.DB.Raw(`SELECT MAX(number) FROM issues WHERE project_id=?`, v.ProjectID).Scan(&maxNumber).Error; err != nil {
				return v, err
			}
			if maxNumber.Valid {
				v.Number = int(maxNumber.Int64) + 1
			}
		}
	}
	if !preserveStatus {
		if v.TrackerClosed() && v.Status != "closed" {
			v.Status = "closed"
			v.CloseSource = "external"
		}
		if v.Status == "closed" {
			if v.CloseSource == "" {
				if ok && old.Status == "closed" {
					v.CloseSource = old.CloseSource
					if v.CloseSource == "" {
						v.CloseSource = "manual" // pre-CloseSource manual close
					}
				} else if v.TrackerClosed() {
					v.CloseSource = "external"
				} else {
					v.CloseSource = "manual"
				}
			}
		} else {
			v.CloseSource = ""
		}
		if v.Status == "done" || v.Status == "closed" || v.Status == "cancelled" || v.GongfengClosed() {
			v.AutomationState = "ignored"
		}
	}
	if v.AssigneeUserID == 0 {
		if project, found := r.projects.Project(v.ProjectID); found {
			v.AssigneeUserID = project.OwnerID
		}
	}
	// Completion is a lifecycle event, not an editable client timestamp. Keep
	// legacy unknown times unknown on ordinary edits, and clear on reopening.
	v.CompletedAt = time.Time{}
	if ok && v.Completed() {
		if old.Completed() {
			v.CompletedAt = old.CompletedAt
		} else {
			v.CompletedAt = now
		}
	}
	if v.WithoutSOP() {
		v.SOPMode = domain.IssueSOPNone
		v.WorkflowID, v.PlaybookID, v.SOPBindings = "", "", nil
		v.AutomationState = "ignored"
	} else {
		v.SOPMode = ""
		bindDefaultWorkflow(&v, r.projectWorkflowID(v.ProjectID), r.projectIssueWorkflowID(v.ProjectID))
	}
	v.UpdatedAt = now
	return v, nil
}

// prepareSourceSnapshot normalizes the connector-owned identity, preserves the
// platform-owned intake time, and enforces the coverage contract before the
// snapshot reaches storage.
func prepareSourceSnapshot(snapshot domain.IssueSourceSnapshot, old *domain.IssueSourceSnapshot, now time.Time) (domain.IssueSourceSnapshot, error) {
	snapshot.Provider = strings.ToLower(strings.TrimSpace(snapshot.Provider))
	snapshot.Organization = strings.ToLower(strings.TrimSpace(snapshot.Organization))
	snapshot.Space = strings.ToLower(strings.TrimSpace(snapshot.Space))
	snapshot.WorkItemType = strings.ToLower(strings.TrimSpace(snapshot.WorkItemType))
	snapshot.ExternalID = strings.TrimSpace(snapshot.ExternalID)
	if old != nil && !old.IntakeAt.IsZero() {
		snapshot.IntakeAt = old.IntakeAt
	} else if snapshot.IntakeAt.IsZero() {
		snapshot.IntakeAt = now
	}
	if snapshot.SyncedAt.IsZero() {
		snapshot.SyncedAt = now
	}
	if err := snapshot.Validate(); err != nil {
		return snapshot, err
	}
	return snapshot, nil
}

// sourceDescriptionWasRead reports whether this sync actually read the source
// body. empty means the source returned an empty body; it is still a read, so
// its hash may replace the local working copy. absent, unavailable and
// unsupported mean the body is unknown and must not overwrite local text.
func sourceDescriptionWasRead(snapshot domain.IssueSourceSnapshot) bool {
	state, ok := snapshot.Coverage(domain.SourceFieldDescription)
	if !ok {
		return false
	}
	return state == domain.SourceCoveragePresent || state == domain.SourceCoverageEmpty
}

func (r *IssuesRepo) writeIssue(v domain.Issue) error {
	return upsert(r.DB, "issues", issueValues(v))
}

func issueValues(v domain.Issue) map[string]any {
	stored := v
	stored.SourceSnapshot = nil
	ext := ""
	if v.ExternalRef != nil {
		ext = v.ExternalRef.ExternalID
	}
	var assignee any
	if v.AssigneeUserID > 0 {
		assignee = v.AssigneeUserID
	}
	return map[string]any{
		"id": v.ID, "project_id": v.ProjectID, "number": v.Number, "title": v.Title,
		"status": v.Status, "kind": v.Kind, "source": v.Source, "workflow_id": v.WorkflowID,
		"assignee_user_id": assignee, "external_id": ext, "payload": mustJSON(stored),
		"created_at": timePtr(v.CreatedAt), "updated_at": timePtr(v.UpdatedAt),
	}
}

// ResponsibleUser resolves the explicit issue responsibility first and falls
// back to the project's separately configured owner.
func (r *IssuesRepo) ResponsibleUser(issue domain.Issue) (domain.User, error) {
	userID := issue.AssigneeUserID
	if userID == 0 {
		project, ok := r.projects.Project(issue.ProjectID)
		if !ok || project.OwnerID == 0 {
			return domain.User{}, errors.New("项目未配置 Owner，需求也未配置责任人")
		}
		userID = project.OwnerID
	}
	user, ok := r.users.User(userID)
	if !ok {
		return domain.User{}, errors.New("需求责任人或项目 Owner 未关联有效用户")
	}
	return user, nil
}

// projectWorkflowID returns the project's configured default LOOP.
// DefaultIssueWorkflow returns the LOOP a new issue of the project would be
// bound to when it is saved without one (see bindDefaultWorkflow).
func (r *IssuesRepo) DefaultIssueWorkflow(projectID, source, kind string) string {
	v := domain.Issue{ProjectID: projectID, Source: source, Kind: kind}
	bindDefaultWorkflow(&v, r.projectWorkflowID(projectID), r.projectIssueWorkflowID(projectID))
	return v.WorkflowID
}

func (r *IssuesRepo) projectWorkflowID(projectID string) string {
	if strings.TrimSpace(projectID) == "" {
		return ""
	}
	if p, ok := payloadOne[domain.Project](r.DB, "projects", projectID); ok {
		return strings.TrimSpace(p.WorkflowID)
	}
	return ""
}

func (r *IssuesRepo) projectIssueWorkflowID(projectID string) string {
	id := ProjectIssueWorkflowID(projectID)
	if id == "" {
		return ""
	}
	if _, ok := payloadOne[domain.WorkflowDefinition](r.DB, "workflows", id); ok {
		return id
	}
	return ""
}

func (r *IssuesRepo) IssueHasTask(issueID string) bool {
	return r.IssueHasTaskForWorkflow(issueID, "")
}

func (r *IssuesRepo) IssueHasTaskForWorkflow(issueID, workflowID string) bool {
	issueID = strings.TrimSpace(issueID)
	if issueID == "" {
		return false
	}
	workflowID = strings.TrimSpace(workflowID)
	for _, task := range r.tasks.Tasks() {
		if task.IssueID != issueID {
			continue
		}
		taskWF := strings.TrimSpace(task.WorkflowID)
		// 旧 Task 可能没有 workflowId，按「这条需求已经跑过」处理，避免定时任务重复派发。
		if workflowID == "" || taskWF == "" || taskWF == workflowID {
			return true
		}
	}
	if workflowID != "" {
		return false
	}
	if issue, ok := r.Issue(issueID); ok && strings.TrimSpace(issue.LatestTaskID) != "" {
		return true
	}
	return false
}

// ---------- Issue comments ----------

func (r *IssuesRepo) Comments(issueID string) []domain.IssueComment {
	out := payloadList[domain.IssueComment](r.DB, "issue_comments", "issue_id = ?", issueID)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (r *IssuesRepo) PutComment(v domain.IssueComment) error {
	v.CreatedAt = time.Now().UTC()
	return upsert(r.DB, "issue_comments", map[string]any{
		"id": v.ID, "issue_id": v.IssueID, "payload": mustJSON(v), "created_at": timePtr(v.CreatedAt),
	})
}
