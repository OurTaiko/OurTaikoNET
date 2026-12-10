-- Programs that run the website as a browser would, under a browser's name, were counted as
-- visitors: nothing in what they send tells them from one. They come from the networks of
-- hosting companies, where nobody reads a website from. The views from those networks are no
-- longer counted (internal/visits, Excluded, which lists the same networks), and the views
-- already kept from them, which were never a visitor's, are deleted here.
--
-- What production showed between 2026-11-22 and 2026-12-09: about 1,240 addresses in these
-- networks and 2,549 views, each address showing one or two pages and never returning, under six
-- browser names taken in turn; none behaved as a reader does. The bounds are those of the
-- addresses seen, not of the companies' whole networks, so that their customers elsewhere stay
-- counted. Google's is its crawlers' own network (GoogleOther was counted there).
--
-- The views made before 0016 have no address and stay: which of them were a program's cannot be
-- told. Deleting again deletes nothing more.
DELETE FROM net.visit_views
 WHERE address <<= ANY (ARRAY[
    -- Google crawlers
    '66.249.64.0/19',
    -- A crawler under browser names
    '142.86.0.0/17',
    -- Tencent Cloud
    '43.130.0.0/18',
    '43.135.128.0/18',
    '43.153.0.0/17',
    '43.159.128.0/18',
    '43.172.64.0/18',
    '43.173.64.0/18',
    '49.51.0.0/16',
    '170.106.0.0/16',
    -- Huawei Cloud
    '49.0.200.0/21',
    '94.74.80.0/20',
    '101.44.160.0/22',
    '110.238.104.0/21',
    '111.119.192.0/18',
    '114.119.184.0/21',
    '119.8.160.0/19',
    '119.13.104.0/21',
    '124.243.128.0/18',
    '159.138.64.0/18',
    '166.108.192.0/20',
    '188.239.8.0/21',
    '190.92.216.0/22'
]::cidr[]);
