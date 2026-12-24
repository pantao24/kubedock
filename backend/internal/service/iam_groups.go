package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

type IAMGroupInput struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	SourceType  string  `json:"source_type"`
	ExternalID  *string `json:"external_id"`
}

type IAMGroup struct {
	IAMGroupInput
	ID           int64     `json:"id"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	MemberCount  int64     `json:"member_count"`
	BindingCount int64     `json:"binding_count"`
}

type IAMGroupMember struct {
	UserID      int64     `json:"user_id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	AddedBy     string    `json:"added_by"`
	CreatedAt   time.Time `json:"created_at"`
}

const iamGroupsSelect = "SELECT " + db.IAMGroupProjection + " FROM iam_groups g"

func (s *KubeDockService) ListIAMGroups(ctx context.Context) ([]IAMGroup, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	return iamList[IAMGroup](ctx, store.IAMQueries(), iamGroupsSelect+" ORDER BY g.code")
}

func (s *KubeDockService) GetIAMGroup(ctx context.Context, id int64) (group IAMGroup, err error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return group, err
	}
	err = store.IAMQueries().QueryRow(ctx, iamGroupsSelect+" WHERE g.id=$1", id).Scan(&group)
	return group, iamError(err)
}

func (s *KubeDockService) SaveIAMGroup(ctx context.Context, id int64, input IAMGroupInput, actor TeamMember) (group IAMGroup, err error) {
	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)
	if input.SourceType == "" {
		input.SourceType = "local"
	}
	if !roleSlug.MatchString(input.Code) || input.Name == "" {
		return group, ErrIAMInvalid
	}
	switch input.SourceType {
	case "local", "ldap", "oa_sync", "oidc":
	default:
		return group, ErrIAMInvalid
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return group, err
	}
	action := "iam.group.update"
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		args := []any{input.Code, input.Name, input.Description, input.SourceType, input.ExternalID}
		if id == 0 {
			action = "iam.group.create"
			if err := q.QueryRow(ctx, `INSERT INTO iam_groups(code,name,description,source_type,external_id)
    VALUES($1,$2,$3,$4,$5) RETURNING id`, args...).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := q.Exec(ctx, `UPDATE iam_groups SET code=$1,name=$2,description=$3,source_type=$4,external_id=$5,updated_at=now() WHERE id=$6`, append(args, id)...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrIAMNotFound
			}
		}
		return q.QueryRow(ctx, iamGroupsSelect+" WHERE g.id=$1", id).Scan(&group)
	})
	if err == nil {
		s.auditIAMGroup(actor, action, id, "")
	}
	return group, iamError(err)
}

func (s *KubeDockService) DeleteIAMGroup(ctx context.Context, id int64, actor TeamMember) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	tag, err := store.IAMQueries().Exec(ctx, "DELETE FROM iam_groups WHERE id=$1", id)
	if err != nil {
		return iamError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrIAMNotFound
	}
	s.auditIAMGroup(actor, "iam.group.delete", id, "")
	return nil
}

func (s *KubeDockService) ListIAMGroupMembers(ctx context.Context, id int64) (members []IAMGroupMember, err error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		if err := q.QueryRow(ctx, "SELECT id FROM iam_groups WHERE id=$1 FOR KEY SHARE", id).Scan(&id); err != nil {
			return err
		}
		members, err = iamList[IAMGroupMember](ctx, q, `SELECT jsonb_build_object('user_id',u.id,'username',u.username,
   'display_name',u.display_name,'added_by',m.added_by,'created_at',m.created_at)
   FROM iam_group_members m JOIN iam_users u ON u.id=m.user_id WHERE m.group_id=$1 ORDER BY u.username`, id)
		return err
	})
	return members, iamError(err)
}

func (s *KubeDockService) AddIAMGroupMembers(ctx context.Context, id int64, userIDs []int64, actor TeamMember) error {
	if len(userIDs) == 0 {
		return ErrIAMInvalid
	}
	for _, uid := range userIDs {
		if uid <= 0 {
			return ErrIAMInvalid
		}
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		if err := q.QueryRow(ctx, "SELECT id FROM iam_groups WHERE id=$1 FOR KEY SHARE", id).Scan(&id); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `INSERT INTO iam_group_members(group_id,user_id,added_by)
   SELECT $1,uid,$3 FROM unnest($2::bigint[]) AS uid ON CONFLICT DO NOTHING`, id, userIDs, actor.Username)
		return err
	})
	if err == nil {
		s.auditIAMGroup(actor, "iam.group.members.add", id, fmt.Sprint(userIDs))
	}
	return iamError(err)
}

func (s *KubeDockService) RemoveIAMGroupMember(ctx context.Context, id, userID int64, actor TeamMember) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	tag, err := store.IAMQueries().Exec(ctx, "DELETE FROM iam_group_members WHERE group_id=$1 AND user_id=$2", id, userID)
	if err != nil {
		return iamError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrIAMNotFound
	}
	s.auditIAMGroup(actor, "iam.group.members.remove", id, fmt.Sprint(userID))
	return nil
}

func (s *KubeDockService) auditIAMGroup(actor TeamMember, action string, id int64, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordAuditLocked(actor.Username, actor.Role, action, fmt.Sprintf("iam/group/%d", id), "success", detail)
}
