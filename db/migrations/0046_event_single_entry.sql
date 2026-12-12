-- An event may take one chart of each uploader and no more (single_entry). While a chart of
-- theirs is entered, the uploader enters no other; deleting that chart takes its entry along
-- (chart_events), and they may enter again. The server keeps to it as a chart is published
-- (internal/songs/httpapi/events.go, enterEvent).
--
-- 你写我评第三期 is held so from now on. Who had entered several charts by then keeps the first
-- one entered: the later entries are withdrawn. The charts themselves stay published. Running
-- this again withdraws nothing more.

ALTER TABLE net.events ADD COLUMN IF NOT EXISTS single_entry boolean NOT NULL DEFAULT false;
COMMENT ON COLUMN net.events.single_entry IS 'Whether an uploader may have one chart entered in the event at most.';

UPDATE net.events SET single_entry = true WHERE id = 'ni-xie-wo-ping-3' AND NOT single_entry;

-- An entry whose account is gone (entered_by NULL) is nobody's second.
DELETE FROM fanmade.chart_events later
 USING fanmade.chart_events first
 WHERE later.event_id = 'ni-xie-wo-ping-3'
   AND first.event_id = later.event_id
   AND first.entered_by = later.entered_by
   AND (first.entered_at, first.chart_id) < (later.entered_at, later.chart_id);
