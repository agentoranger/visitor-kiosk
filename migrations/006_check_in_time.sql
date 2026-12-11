-- The check-out list, the search by date and the midnight close each ask for
-- one site's check-ins in a span of time. Without this they read every
-- check-in the installation ever recorded, and the record only grows.
CREATE INDEX event_check_in_at ON event (site, at) WHERE type = 'check_in';
