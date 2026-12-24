package db

// IAMGroupProjection includes counts of members and binding records.
const IAMGroupProjection = `to_jsonb(g) || jsonb_build_object(
    'member_count', (SELECT count(*) FROM iam_group_members m WHERE m.group_id=g.id),
    'binding_count', (SELECT count(*) FROM iam_bindings b WHERE b.group_id=g.id))`
