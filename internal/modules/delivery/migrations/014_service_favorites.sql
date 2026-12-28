CREATE TABLE delivery_service_favorites (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL,
 project_id TEXT NOT NULL, service TEXT NOT NULL,
 PRIMARY KEY(space_id, member_id, project_id, service)
);
CREATE INDEX delivery_favorite_service ON delivery_service_favorites(space_id, project_id, service);
