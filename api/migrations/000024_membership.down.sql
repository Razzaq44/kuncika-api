DELETE FROM role_permissions WHERE permission IN ('member.read', 'member.review');
ALTER TABLE handovers DROP COLUMN deposit_amount, DROP COLUMN deposit_note;
DROP TABLE membership_events;
DROP TABLE memberships;
