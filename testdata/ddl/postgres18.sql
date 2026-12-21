DROP TABLE IF EXISTS reservations;
DROP TABLE IF EXISTS rooms;
DROP TABLE IF EXISTS virtual_generated_columns;

CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE rooms (
  id int NOT NULL,
  valid_at daterange NOT NULL,
  name text NOT NULL,
  CONSTRAINT rooms_pk PRIMARY KEY (id, valid_at WITHOUT OVERLAPS)
);
COMMENT ON TABLE rooms IS 'Rooms with a temporal primary key';

CREATE TABLE reservations (
  id int NOT NULL,
  room_id int NOT NULL,
  during daterange NOT NULL,
  CONSTRAINT reservations_pk PRIMARY KEY (id, during WITHOUT OVERLAPS),
  CONSTRAINT reservations_room_id_fk FOREIGN KEY (room_id, PERIOD during) REFERENCES rooms (id, PERIOD valid_at)
);
COMMENT ON TABLE reservations IS 'Reservations with a temporal foreign key';

CREATE TABLE virtual_generated_columns (
  base int,
  derived int GENERATED ALWAYS AS (base + 1) VIRTUAL
);
COMMENT ON TABLE virtual_generated_columns IS 'Table with a virtual generated column';
