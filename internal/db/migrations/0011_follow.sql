-- Following a person or a company is having them in the Monitoring list.
ALTER TABLE person ADD COLUMN works_checked_on TEXT; -- NULL: nobody followed them yet

-- The new works of the followed that are known, so that each is told once.
CREATE TABLE person_new_work (
    person_id   TEXT NOT NULL REFERENCES person(id) ON DELETE CASCADE,
    metadata_id TEXT NOT NULL REFERENCES metadata(id) ON DELETE CASCADE,
    release     TEXT,           -- 2027, 2027-03 or 2027-03-18, '' when it is not known; NULL: not to come any more
    PRIMARY KEY (person_id, metadata_id)
);
CREATE INDEX person_new_work_metadata ON person_new_work(metadata_id);
