### Changed

- 访问统计: the categories are finer. Updates, cloud storage, development, productivity, shopping and payments, ads and analytics and network services are their own categories, so `web` no longer hides most of the traffic; the download category keeps game content servers and torrent sites. The QoS defaults put download, update, cloud storage and developer traffic at low priority.

### Added

- 访问统计: filter by transport (`transport=tcp|udp` on the admin and user destination routes). The answer splits the traffic into TCP and UDP and lists each destination's transports, and the console shows both.
