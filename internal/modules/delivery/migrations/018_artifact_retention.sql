CREATE TABLE delivery_artifact_retention (
    space_id TEXT NOT NULL, project_id TEXT NOT NULL, service TEXT NOT NULL, environment TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK(revision > 0), max_builds INTEGER NOT NULL, max_days INTEGER NOT NULL,
    PRIMARY KEY(space_id, project_id, service, environment),
    CHECK ((max_builds=0 AND max_days=0) OR (max_builds BETWEEN 1 AND 1000 AND max_days BETWEEN 1 AND 3650)),
    CHECK (service='' OR project_id<>''),
    CHECK (environment='' OR service<>'')
);
