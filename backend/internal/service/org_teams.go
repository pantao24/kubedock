package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Team has an immutable ID so renaming a team or moving it across departments
// never breaks service ownership. Merging two teams losslessly migrates all apps & members.
type Team struct {
	ID          string    `json:"id"`         // immutable e.g. "team-trade"
	Department  string    `json:"department"` // e.g. "电商研发部"
	Name        string    `json:"name"`       // mutable display name e.g. "交易核心组"
	Lead        string    `json:"lead"`
	Description string    `json:"description"`
	MemberCount int       `json:"member_count"`
	PrimaryApps int       `json:"primary_apps"`
	CollabApps  int       `json:"collab_apps"`
	CreatedAt   time.Time `json:"created_at"`
}

// OrphanServiceItem represents an app whose primary owner departed, transferred, or is unset.
type OrphanServiceItem struct {
	AppCode         string   `json:"app_code"`
	AppName         string   `json:"app_name"`
	Tier            string   `json:"tier"`
	PrimaryTeamID   string   `json:"primary_team_id"`
	PrimaryTeamName string   `json:"primary_team_name"`
	PrimaryOwner    string   `json:"primary_owner"`
	BackupOwner     string   `json:"backup_owner"`
	Reason          string   `json:"reason"`
	SuggestedOwners []string `json:"suggested_owners"`
}

func (s *KubeDockService) seedTeamsData() {
	now := time.Now()
	s.teams = []Team{
		{
			ID:          "team-trade",
			Department:  "电商研发部",
			Name:        "交易核心组",
			Lead:        "李敏",
			Description: "负责订单、购物车、履约交易核心微服务与稳定性保障",
			CreatedAt:   now.Add(-120 * time.Hour),
		},
		{
			ID:          "team-pay",
			Department:  "金融技术部",
			Name:        "支付清算组",
			Lead:        "陈浩",
			Description: "负责支付网关、资金渠道对接与账务清结算",
			CreatedAt:   now.Add(-110 * time.Hour),
		},
		{
			ID:          "team-growth",
			Department:  "电商研发部",
			Name:        "前端与增长组",
			Lead:        "王芳",
			Description: "负责 C 端商城门户、营销活动页与前端基建",
			CreatedAt:   now.Add(-100 * time.Hour),
		},
		{
			ID:          "team-sre",
			Department:  "基础架构部",
			Name:        "平台与 SRE 组",
			Lead:        "张伟",
			Description: "负责 K8s 集群底座、CI/CD 平台治理与大促封网保障",
			CreatedAt:   now.Add(-150 * time.Hour),
		},
	}
}

func (s *KubeDockService) teamNameLocked(id string) string {
	for _, t := range s.teams {
		if t.ID == id {
			return t.Name
		}
	}
	return id
}

func (s *KubeDockService) teamDeptLocked(id string) string {
	for _, t := range s.teams {
		if t.ID == id {
			return t.Department
		}
	}
	return ""
}

func (s *KubeDockService) memberStatusLocked(displayName string) string {
	for _, m := range s.members {
		if m.DisplayName == displayName || m.Username == displayName {
			if m.Status == "" {
				return "missing"
			}
			return m.Status
		}
	}
	return "missing"
}

func (s *KubeDockService) computeOrphanWarningLocked(app *AppSummary) string {
	owner := strings.TrimSpace(app.PrimaryOwner)
	if owner == "" {
		return "未指定主负责人（待认领）"
	}
	st := s.memberStatusLocked(owner)
	switch st {
	case "missing":
		return fmt.Sprintf("主负责人「%s」已从成员列表移除，请尽快认领新负责人", owner)
	case "departed":
		return fmt.Sprintf("主负责人「%s」已离职，请尽快交接认领", owner)
	case "transferred":
		return fmt.Sprintf("主负责人「%s」已转组，请确认或重新认领", owner)
	}
	return ""
}

func (s *KubeDockService) hydrateAppOwnershipLocked(cp *AppSummary) {
	if cp.PrimaryTeamID != "" {
		cp.PrimaryTeamName = s.teamNameLocked(cp.PrimaryTeamID)
		cp.Department = s.teamDeptLocked(cp.PrimaryTeamID)
	}
	if len(cp.CollabTeamIDs) > 0 {
		names := make([]string, 0, len(cp.CollabTeamIDs))
		for _, id := range cp.CollabTeamIDs {
			names = append(names, s.teamNameLocked(id))
		}
		cp.CollabTeamNames = names
	}
	cp.OrphanWarning = s.computeOrphanWarningLocked(cp)
}

// --- Team CRUD, Rename & Merge ---

func (s *KubeDockService) ListTeams() []Team {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Team, len(s.teams))
	for i, t := range s.teams {
		membersCnt := 0
		for _, m := range s.members {
			if m.TeamID == t.ID && m.Status != "departed" {
				membersCnt++
			}
		}
		primaryCnt := 0
		collabCnt := 0
		for _, a := range s.apps {
			if a.PrimaryTeamID == t.ID {
				primaryCnt++
			}
			for _, cid := range a.CollabTeamIDs {
				if cid == t.ID {
					collabCnt++
				}
			}
		}
		t.MemberCount = membersCnt
		t.PrimaryApps = primaryCnt
		t.CollabApps = collabCnt
		out[i] = t
	}
	return out
}

func (s *KubeDockService) CreateTeam(actor, id, department, name, lead, desc string) (*Team, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !strings.HasPrefix(id, "team-") {
		id = "team-" + id
	}
	if !validAppCodeRe.MatchString(id) {
		return nil, errors.New("团队标识仅支持小写字母、数字和中划线")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(department) == "" {
		return nil, errors.New("所属部门和小组名称不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "org_team:manage") {
		s.recordAuditLocked(actorName, actorRole, "create_team", "team/"+id, "blocked", "仅平台管理员可新建团队")
		return nil, errors.New("权限不足：仅平台管理员（Platform Admin）可新建小组")
	}
	for _, t := range s.teams {
		if t.ID == id {
			return nil, fmt.Errorf("团队 ID %q 已存在", id)
		}
	}
	item := Team{
		ID:          id,
		Department:  strings.TrimSpace(department),
		Name:        strings.TrimSpace(name),
		Lead:        strings.TrimSpace(lead),
		Description: strings.TrimSpace(desc),
		CreatedAt:   time.Now(),
	}
	s.teams = append(s.teams, item)
	s.recordAuditLocked(actorName, actorRole, "create_team", "team/"+id, "allowed", fmt.Sprintf("在「%s」下新建小组「%s」(%s)", item.Department, item.Name, item.ID))
	s.persistAsyncLocked()
	return &item, nil
}

// UpdateTeam renames a team or moves it across departments; because apps bind to immutable Team.ID,
// all apps automatically display the updated team name & department with zero manual edits.
func (s *KubeDockService) UpdateTeam(actor, id, department, name, lead, desc string) (*Team, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "org_team:manage") {
		s.recordAuditLocked(actorName, actorRole, "update_team", "team/"+id, "blocked", "仅平台管理员可修改团队信息")
		return nil, errors.New("权限不足：仅平台管理员可更名或调整部门归属")
	}
	for i := range s.teams {
		if s.teams[i].ID == id {
			oldName := s.teams[i].Name
			oldDept := s.teams[i].Department
			if strings.TrimSpace(name) != "" {
				s.teams[i].Name = strings.TrimSpace(name)
			}
			if strings.TrimSpace(department) != "" {
				s.teams[i].Department = strings.TrimSpace(department)
			}
			if strings.TrimSpace(lead) != "" {
				s.teams[i].Lead = strings.TrimSpace(lead)
			}
			if strings.TrimSpace(desc) != "" {
				s.teams[i].Description = strings.TrimSpace(desc)
			}
			// Also sync member department label
			for j := range s.members {
				if s.members[j].TeamID == id {
					s.members[j].Department = s.teams[i].Department
				}
			}
			s.recordAuditLocked(actorName, actorRole, "update_team", "team/"+id, "allowed",
				fmt.Sprintf("团队更名/调整：%s/%s -> %s/%s（名下所有服务已自动无损联动）", oldDept, oldName, s.teams[i].Department, s.teams[i].Name))
			s.persistAsyncLocked()
			cp := s.teams[i]
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("team %q not found", id)
}

// MergeTeams losslessly migrates all apps (primary & collab) and members from sourceTeamID into targetTeamID.
func (s *KubeDockService) MergeTeams(actor, sourceTeamID, targetTeamID string) (int, int, error) {
	if sourceTeamID == "" || targetTeamID == "" || sourceTeamID == targetTeamID {
		return 0, 0, errors.New("请选择两个不同的小组进行合并")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "org_team:manage") {
		s.recordAuditLocked(actorName, actorRole, "merge_teams", sourceTeamID+"->"+targetTeamID, "blocked", "仅平台管理员可执行小组合并")
		return 0, 0, errors.New("权限不足：仅平台管理员（Platform Admin）可执行小组合并")
	}

	srcIdx, dstIdx := -1, -1
	for i := range s.teams {
		if s.teams[i].ID == sourceTeamID {
			srcIdx = i
		}
		if s.teams[i].ID == targetTeamID {
			dstIdx = i
		}
	}
	if srcIdx < 0 || dstIdx < 0 {
		return 0, 0, errors.New("源小组或目标小组不存在")
	}
	srcName := s.teams[srcIdx].Name
	dstName := s.teams[dstIdx].Name
	dstDept := s.teams[dstIdx].Department

	migratedApps := 0
	for _, app := range s.apps {
		changed := false
		if app.PrimaryTeamID == sourceTeamID {
			app.PrimaryTeamID = targetTeamID
			changed = true
		}
		// Deduplicate collab team IDs and remove targetTeamID if it's already primary
		newCollabs := make([]string, 0, len(app.CollabTeamIDs))
		seen := map[string]bool{app.PrimaryTeamID: true}
		for _, cid := range app.CollabTeamIDs {
			if cid == sourceTeamID {
				cid = targetTeamID
				changed = true
			}
			if !seen[cid] {
				seen[cid] = true
				newCollabs = append(newCollabs, cid)
			}
		}
		app.CollabTeamIDs = newCollabs
		if changed {
			migratedApps++
		}
	}

	migratedMembers := 0
	for i := range s.members {
		if s.members[i].TeamID == sourceTeamID {
			s.members[i].TeamID = targetTeamID
			s.members[i].Department = dstDept
			migratedMembers++
		}
	}

	// Do not expand a temporary grant to the whole destination team or a reused ID.
	s.clusterGrants = slices.DeleteFunc(s.clusterGrants, func(g ClusterNamespaceGrant) bool { return g.SubjectType == "team" && g.SubjectID == sourceTeamID })
	s.teams = append(s.teams[:srcIdx], s.teams[srcIdx+1:]...)
	s.recordAuditLocked(actorName, actorRole, "merge_teams", sourceTeamID+"->"+targetTeamID, "allowed",
		fmt.Sprintf("合并小组「%s」→「%s」：无损迁移 %d 个服务归属与 %d 名成员", srcName, dstName, migratedApps, migratedMembers))
	s.persistAsyncLocked()
	return migratedApps, migratedMembers, nil
}

// SplitTeamRequest defines a lossless 1-to-2 team split operation (keep source team, carve out a new team).
type SplitTeamRequest struct {
	SourceTeamID           string   `json:"source_team_id"`
	RenameSourceName       string   `json:"rename_source_name"`
	NewTeamID              string   `json:"new_team_id"`
	NewDepartment          string   `json:"new_department"`
	NewTeamName            string   `json:"new_team_name"`
	NewTeamLead            string   `json:"new_team_lead"`
	NewTeamDescription     string   `json:"new_team_description"`
	MoveAppCodes           []string `json:"move_app_codes"`
	MoveMemberIDs          []int64  `json:"move_member_ids"`
	KeepSourceAsCollab     bool     `json:"keep_source_as_collab"`
	ReassignDetachedToLead bool     `json:"reassign_detached_to_lead"`
}

type SplitTeamResult struct {
	SourceTeam     Team `json:"source_team"`
	NewTeam        Team `json:"new_team"`
	MovedApps      int  `json:"moved_apps"`
	MovedMembers   int  `json:"moved_members"`
	ReassignedApps int  `json:"reassigned_apps"`
}

// SplitTeam splits one source team into two: keeps the source team (optionally renamed),
// creates a new team, moves selected apps & members, optionally retains source team as a
// transitional collaborator, and reassigns detached owners so no orphan/cross-team drift occurs.
func (s *KubeDockService) SplitTeam(actor string, req SplitTeamRequest) (*SplitTeamResult, error) {
	newID := strings.ToLower(strings.TrimSpace(req.NewTeamID))
	if newID == "" {
		return nil, errors.New("新小组的不变团队 ID 不能为空")
	}
	if !strings.HasPrefix(newID, "team-") {
		newID = "team-" + newID
	}
	if !validAppCodeRe.MatchString(newID) {
		return nil, errors.New("新团队标识仅支持小写字母、数字和中划线")
	}
	newName := strings.TrimSpace(req.NewTeamName)
	if newName == "" {
		return nil, errors.New("新小组名称不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "org_team:manage") {
		s.recordAuditLocked(actorName, actorRole, "split_team", req.SourceTeamID+"->"+newID, "blocked", "仅平台管理员可执行小组拆分")
		return nil, errors.New("权限不足：仅平台管理员（Platform Admin）可执行小组拆分")
	}

	srcIdx := -1
	for i := range s.teams {
		if s.teams[i].ID == req.SourceTeamID {
			srcIdx = i
		}
		if s.teams[i].ID == newID {
			return nil, fmt.Errorf("新团队 ID %q 已存在", newID)
		}
	}
	if srcIdx < 0 {
		return nil, fmt.Errorf("源小组 %q 不存在", req.SourceTeamID)
	}

	srcTeam := &s.teams[srcIdx]
	oldSrcName := srcTeam.Name
	if strings.TrimSpace(req.RenameSourceName) != "" {
		srcTeam.Name = strings.TrimSpace(req.RenameSourceName)
	}

	newDept := strings.TrimSpace(req.NewDepartment)
	if newDept == "" {
		newDept = srcTeam.Department
	}

	moveMemberSet := make(map[int64]bool, len(req.MoveMemberIDs))
	for _, mid := range req.MoveMemberIDs {
		moveMemberSet[mid] = true
	}

	movedMembers := 0
	var firstMovedActive string
	for i := range s.members {
		if moveMemberSet[s.members[i].ID] && s.members[i].TeamID == srcTeam.ID {
			s.members[i].TeamID = newID
			s.members[i].Department = newDept
			movedMembers++
			if firstMovedActive == "" && (s.members[i].Status == "" || s.members[i].Status == "active") {
				firstMovedActive = s.members[i].DisplayName
			}
		}
	}

	newLead := strings.TrimSpace(req.NewTeamLead)
	if newLead == "" {
		newLead = firstMovedActive
	}
	if newLead == "" {
		newLead = srcTeam.Lead
	}

	newTeam := Team{
		ID:          newID,
		Department:  newDept,
		Name:        newName,
		Lead:        newLead,
		Description: strings.TrimSpace(req.NewTeamDescription),
		CreatedAt:   time.Now(),
	}
	s.teams = append(s.teams, newTeam)

	// Helper lookup: which team does a member display name currently belong to?
	memberTeam := make(map[string]string, len(s.members))
	for _, m := range s.members {
		memberTeam[m.DisplayName] = m.TeamID
	}

	moveAppSet := make(map[string]bool, len(req.MoveAppCodes))
	for _, code := range req.MoveAppCodes {
		moveAppSet[strings.TrimSpace(code)] = true
	}

	movedApps := 0
	reassignedApps := 0
	for _, app := range s.apps {
		if !moveAppSet[app.Code] || app.PrimaryTeamID != srcTeam.ID {
			continue
		}
		app.PrimaryTeamID = newTeam.ID

		// Rebuild collab list: exclude new primary team, optionally keep source team as transitional collab
		seen := map[string]bool{newTeam.ID: true}
		cleanCollabs := make([]string, 0, len(app.CollabTeamIDs)+1)
		if req.KeepSourceAsCollab && !seen[srcTeam.ID] {
			seen[srcTeam.ID] = true
			cleanCollabs = append(cleanCollabs, srcTeam.ID)
		}
		for _, cid := range app.CollabTeamIDs {
			if !seen[cid] {
				seen[cid] = true
				cleanCollabs = append(cleanCollabs, cid)
			}
		}
		app.CollabTeamIDs = cleanCollabs

		// Detached owner guardrail: if primary owner remained in old team, hand over to new lead
		// and demote old active owner to backup owner for smooth transition.
		if req.ReassignDetachedToLead && app.PrimaryOwner != "" {
			if ownerTeam, exists := memberTeam[app.PrimaryOwner]; exists && ownerTeam != newTeam.ID {
				candidate := newLead
				if candidate == "" || s.memberStatusLocked(candidate) != "active" {
					candidate = firstMovedActive
				}
				if candidate != "" && candidate != app.PrimaryOwner {
					oldOwner := app.PrimaryOwner
					app.PrimaryOwner = candidate
					if s.memberStatusLocked(oldOwner) == "active" {
						app.BackupOwner = oldOwner
					}
					app.Owners = buildOwnersSlice(app.PrimaryOwner, app.BackupOwner)
					if len(app.Owners) > 0 {
						app.ApprovalPolicy.Approvers = append([]string(nil), app.Owners...)
					}
					reassignedApps++
				}
			}
		}
		movedApps++
	}

	s.recordAuditLocked(actorName, actorRole, "split_team", srcTeam.ID+"->"+newTeam.ID, "allowed",
		fmt.Sprintf("拆分小组「%s」→ 原组「%s」+ 新组「%s」：划拨 %d 个服务（%d 个自动衔接主/备负责人，过渡期协责=%v）与 %d 名成员",
			oldSrcName, srcTeam.Name, newTeam.Name, movedApps, reassignedApps, req.KeepSourceAsCollab, movedMembers))
	s.persistAsyncLocked()

	return &SplitTeamResult{
		SourceTeam:     *srcTeam,
		NewTeam:        newTeam,
		MovedApps:      movedApps,
		MovedMembers:   movedMembers,
		ReassignedApps: reassignedApps,
	}, nil
}

// --- Member Status (Active / Departed / Transferred) & One-Click Handover ---

func (s *KubeDockService) SetMemberStatus(actor string, memberID int64, status string) (*TeamMember, error) {
	if status != "active" && status != "departed" && status != "transferred" {
		return nil, fmt.Errorf("不支持的成员状态: %s", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if !s.hasPermissionLocked(actor, "member:manage") {
		s.recordAuditLocked(actorName, actorRole, "member_status", fmt.Sprintf("member/%d", memberID), "blocked", "仅平台管理员可变更成员在职/离职状态")
		return nil, errors.New("权限不足：仅平台管理员可变更成员在职状态")
	}
	for i := range s.members {
		if s.members[i].ID == memberID {
			if status != "active" && s.lastAdminLocked(s.members[i]) {
				return nil, errors.New("必须保留至少一名在职平台管理员")
			}
			s.members[i].Status = status
			if status != "active" {
				s.revokeSessionsLocked(memberID)
			}
			statusCN := map[string]string{"active": "在职", "departed": "已离职", "transferred": "已转组"}[status]
			s.recordAuditLocked(actorName, actorRole, "member_status", "member/"+s.members[i].DisplayName, "allowed",
				fmt.Sprintf("成员「%s」状态变更为【%s】，已自动触发名下服务孤儿巡检", s.members[i].DisplayName, statusCN))
			s.persistAsyncLocked()
			cp := s.members[i]
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("member %d not found", memberID)
}

// HandoverMemberApps transfers all apps owned by fromMember to toMember in one atomic operation.
func (s *KubeDockService) HandoverMemberApps(actor, fromMember, toMember string) (int, error) {
	fromMember = strings.TrimSpace(fromMember)
	toMember = strings.TrimSpace(toMember)
	if fromMember == "" || toMember == "" || fromMember == toMember {
		return 0, errors.New("交接人与接收人不能为空且不能为同一人")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	if actorRole != RolePlatformAdmin && (actorRole != RoleAppOwner || actorName != fromMember) {
		s.recordAuditLocked(actorName, actorRole, "handover_apps", fromMember+"->"+toMember, "blocked", "越权拦截：仅应用负责人或平台管理员可执行交接")
		return 0, errors.New("权限不足：仅应用负责人或平台管理员可执行批量交接")
	}
	if s.memberStatusLocked(toMember) != "active" {
		return 0, fmt.Errorf("接收人「%s」当前不是在职状态，请选择在职同事接收", toMember)
	}

	transferred := 0
	for _, app := range s.apps {
		changed := false
		if app.PrimaryOwner == fromMember {
			app.PrimaryOwner = toMember
			changed = true
		}
		if app.BackupOwner == fromMember {
			if app.PrimaryOwner != toMember {
				app.BackupOwner = toMember
			} else {
				app.BackupOwner = ""
			}
			changed = true
		}
		if changed {
			app.Owners = buildOwnersSlice(app.PrimaryOwner, app.BackupOwner)
			app.ApprovalPolicy.Approvers = append([]string(nil), app.Owners...)
			transferred++
		}
	}

	s.recordAuditLocked(actorName, actorRole, "handover_apps", fromMember+"->"+toMember, "allowed",
		fmt.Sprintf("一键批量交接完成：将「%s」名下 %d 个服务的负责权与审批权转交给「%s」", fromMember, transferred, toMember))
	s.persistAsyncLocked()
	return transferred, nil
}

// UpdateAppOwnership updates an app's primary/collab teams and primary/backup owners (also used to claim orphan services).
func (s *KubeDockService) UpdateAppOwnership(actor, appCode, primaryTeamID string, collabTeamIDs []string, primaryOwner, backupOwner string) (*AppSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	actorName, actorRole := s.resolveActorLocked(actor)
	app := s.apps[appCode]
	if app == nil {
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	m, ok := s.activeMemberLocked(actor)
	canClaim := false
	if actorRole == RoleAppOwner && s.computeOrphanWarningLocked(app) != "" && s.memberStatusLocked(strings.TrimSpace(primaryOwner)) == "active" {
		for _, team := range s.teams {
			if team.ID == app.PrimaryTeamID && team.Lead == actorName {
				canClaim = true
			}
		}
	}
	if !ok || !s.hasPermissionLocked(actor, "app:edit_meta") || !(ownsApp(m, app) || canClaim) {
		return nil, errors.New("权限不足：仅当前应用负责人、平台管理员或认领孤儿服务的原团队负责人可修改归属")
	}
	if strings.TrimSpace(primaryTeamID) != "" {
		app.PrimaryTeamID = strings.TrimSpace(primaryTeamID)
	}
	if collabTeamIDs != nil {
		clean := make([]string, 0, len(collabTeamIDs))
		seen := map[string]bool{app.PrimaryTeamID: true}
		for _, cid := range collabTeamIDs {
			cid = strings.TrimSpace(cid)
			if cid != "" && !seen[cid] {
				seen[cid] = true
				clean = append(clean, cid)
			}
		}
		app.CollabTeamIDs = clean
	}
	if strings.TrimSpace(primaryOwner) != "" {
		app.PrimaryOwner = strings.TrimSpace(primaryOwner)
	}
	app.BackupOwner = strings.TrimSpace(backupOwner)
	app.Owners = buildOwnersSlice(app.PrimaryOwner, app.BackupOwner)
	if len(app.Owners) > 0 {
		app.ApprovalPolicy.Approvers = append([]string(nil), app.Owners...)
	}

	s.recordAuditLocked(actorName, actorRole, "update_ownership", "app/"+app.Code, "allowed",
		fmt.Sprintf("更新归属：主责组=%s，主负责人=%s，备份=%s", s.teamNameLocked(app.PrimaryTeamID), app.PrimaryOwner, app.BackupOwner))
	s.persistAsyncLocked()
	cp := cloneApp(app)
	s.hydrateAppOwnershipLocked(&cp)
	return &cp, nil
}

// ListOrphanServices scans all apps and returns those whose primary owner is missing, departed, or transferred.
func (s *KubeDockService) ListOrphanServices() []OrphanServiceItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []OrphanServiceItem
	for _, app := range s.apps {
		reason := s.computeOrphanWarningLocked(app)
		if reason == "" {
			continue
		}
		var suggested []string
		if app.BackupOwner != "" && s.memberStatusLocked(app.BackupOwner) == "active" {
			suggested = append(suggested, app.BackupOwner)
		}
		for _, m := range s.members {
			if m.TeamID == app.PrimaryTeamID && m.Status == "active" && m.DisplayName != app.BackupOwner {
				suggested = append(suggested, m.DisplayName)
			}
		}
		out = append(out, OrphanServiceItem{
			AppCode:         app.Code,
			AppName:         app.Name,
			Tier:            app.Tier,
			PrimaryTeamID:   app.PrimaryTeamID,
			PrimaryTeamName: s.teamNameLocked(app.PrimaryTeamID),
			PrimaryOwner:    app.PrimaryOwner,
			BackupOwner:     app.BackupOwner,
			Reason:          reason,
			SuggestedOwners: suggested,
		})
	}
	return out
}

func buildOwnersSlice(primary, backup string) []string {
	var out []string
	if strings.TrimSpace(primary) != "" {
		out = append(out, strings.TrimSpace(primary))
	}
	if strings.TrimSpace(backup) != "" && strings.TrimSpace(backup) != strings.TrimSpace(primary) {
		out = append(out, strings.TrimSpace(backup))
	}
	return out
}
