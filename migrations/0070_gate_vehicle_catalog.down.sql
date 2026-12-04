ALTER TABLE gate_request_vehicles DROP CONSTRAINT gate_request_vehicles_vehicle_id_fkey;
ALTER TABLE gate_request_vehicles ADD CONSTRAINT gate_request_vehicles_vehicle_id_fkey
 FOREIGN KEY(vehicle_id) REFERENCES gate_vehicles(id) ON DELETE CASCADE;
ALTER TABLE gate_service_accesses DROP COLUMN catalog_id;
ALTER TABLE gate_vehicles DROP COLUMN catalog_id;
DROP TABLE gate_vehicle_catalog;
DROP FUNCTION gate_plate_key(text);
-- При откате сохраняем личные записи и их идентификаторы; ключи устаревших повторов освобождаем.
WITH duplicates AS (
 SELECT id,row_number() OVER (PARTITION BY person_id,plate_key ORDER BY id) AS position
 FROM gate_vehicles WHERE plate_key<>''
)
UPDATE gate_vehicles v SET plate_key='' FROM duplicates d WHERE d.id=v.id AND d.position>1;
CREATE UNIQUE INDEX gate_vehicles_person_plate_uq ON gate_vehicles(person_id,plate_key) WHERE plate_key<>'';
