CREATE FUNCTION gate_plate_key(value text) RETURNS text LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT translate(regexp_replace(lower(value), '[[:space:]-]+', '', 'g'), 'abcehkmoptxy', 'авсенкмортху')
$$;

CREATE TABLE gate_vehicle_catalog (
 id BIGSERIAL PRIMARY KEY,
 plate_number TEXT NOT NULL DEFAULT '',
 plate_key TEXT GENERATED ALWAYS AS (gate_plate_key(plate_number)) STORED,
 brand TEXT NOT NULL DEFAULT '',
 brand_candidates TEXT[] NOT NULL DEFAULT '{}',
 needs_review BOOLEAN NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX gate_vehicle_catalog_plate_uq ON gate_vehicle_catalog(plate_key) WHERE plate_key<>'';

ALTER TABLE gate_vehicles ADD COLUMN catalog_id BIGINT REFERENCES gate_vehicle_catalog(id);
ALTER TABLE gate_service_accesses ADD COLUMN catalog_id BIGINT REFERENCES gate_vehicle_catalog(id);

WITH source AS (
 SELECT plate_number plate,brand FROM gate_vehicles
 UNION ALL SELECT vehicle_plate,vehicle_brand FROM gate_service_accesses
), brands AS (
 SELECT gate_plate_key(plate) key,min(plate) plate,
   array_agg(DISTINCT btrim(brand) ORDER BY btrim(brand)) FILTER (WHERE btrim(brand)<>'') candidates,
   count(DISTINCT lower(regexp_replace(btrim(brand),'[[:space:]]+',' ','g'))) FILTER (WHERE btrim(brand)<>'') variants
 FROM source WHERE gate_plate_key(plate)<>'' GROUP BY gate_plate_key(plate)
)
INSERT INTO gate_vehicle_catalog(plate_number,brand,brand_candidates,needs_review)
SELECT plate,CASE WHEN variants>1 THEN '' ELSE COALESCE(candidates[1],'') END,
 CASE WHEN variants>1 THEN candidates ELSE '{}' END,variants>1 FROM brands;

UPDATE gate_vehicles v SET catalog_id=c.id FROM gate_vehicle_catalog c WHERE c.plate_key=gate_plate_key(v.plate_number);
UPDATE gate_service_accesses a SET catalog_id=c.id FROM gate_vehicle_catalog c WHERE c.plate_key=gate_plate_key(a.vehicle_plate);

DO $$
DECLARE r RECORD; vehicle BIGINT;
BEGIN
 FOR r IN SELECT id,brand FROM gate_vehicles WHERE catalog_id IS NULL LOOP
  INSERT INTO gate_vehicle_catalog(brand) VALUES (r.brand) RETURNING id INTO vehicle;
  UPDATE gate_vehicles SET catalog_id=vehicle WHERE id=r.id;
 END LOOP;
 FOR r IN SELECT id,vehicle_brand FROM gate_service_accesses WHERE catalog_id IS NULL AND vehicle_brand<>'' LOOP
  INSERT INTO gate_vehicle_catalog(brand) VALUES (r.vehicle_brand) RETURNING id INTO vehicle;
  UPDATE gate_service_accesses SET catalog_id=vehicle WHERE id=r.id;
 END LOOP;
END $$;
CREATE INDEX gate_vehicles_person_catalog_idx ON gate_vehicles(person_id,catalog_id);
CREATE INDEX gate_vehicles_catalog_idx ON gate_vehicles(catalog_id);
ALTER TABLE gate_vehicles ALTER COLUMN catalog_id SET NOT NULL;
ALTER TABLE gate_request_vehicles DROP CONSTRAINT gate_request_vehicles_vehicle_id_fkey;
ALTER TABLE gate_request_vehicles ADD CONSTRAINT gate_request_vehicles_vehicle_id_fkey
 FOREIGN KEY(vehicle_id) REFERENCES gate_vehicles(id);
DROP INDEX gate_vehicles_person_plate_uq;
