-- When it was last asked how much of a work is out. Works that go on are asked
-- again every few days, NULL ones first.
ALTER TABLE metadata ADD COLUMN released_checked_on TEXT;
