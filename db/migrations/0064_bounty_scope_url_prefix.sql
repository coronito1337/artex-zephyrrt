-- Allow URL path-prefix entries in a bounty scope snapshot. The project_scope
-- kind was added by 0063; this relaxes the snapshot-entry check for imports.

ALTER TABLE bounty_scope_entries DROP CONSTRAINT IF EXISTS bounty_scope_entries_kind_check;
ALTER TABLE bounty_scope_entries ADD CONSTRAINT bounty_scope_entries_kind_check
    CHECK (kind IN ('domain', 'url', 'url_prefix', 'ip', 'cidr', 'mobile', 'source', 'hardware', 'other'));
