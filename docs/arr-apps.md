# Sonarr, Radarr, Lidarr and Prowlarr

Downstream answers the part of the SABnzbd API these apps use, so you add it there as a **SABnzbd** download client. **Settings → Apps** in Downstream shows the values to enter. Host and port there are what your browser uses; an app in the same compose network uses the container name instead:

| Field in the app | Value |
| --- | --- |
| Host, Port | Where Downstream runs, for example `downstream` and `8080` in the same compose network |
| URL Base | empty |
| API Key | the SABnzbd key from that settings page, **not** Downstream's main API key |
| Category | a category that exists in Downstream, written in lower case (`tv`, `movies`) |

- **Category.** Create the category in Downstream first (**Settings → Categories**). An unknown category is refused, and the app's "Test" says "Category does not exist". Leaving the app's category empty puts its downloads into Default.
- **Key.** The SABnzbd key only works for this API: it can add NZBs and list and remove the app's jobs, nothing else. The apps send it in the URL, so a reverse proxy may log it; "Generate new key" on the settings page replaces it, and every connected app then needs the new one.
- **Paths in containers.** The apps get the path of each finished download as Downstream sees it, for example `/downloads/completed/tv/Show.S01E01…`. If the app runs in another container with another mount, add a **Remote Path Mapping** in the app (Settings → Download Clients) from Downstream's completed folder to the path the app sees.
- **Root folder.** Your Sonarr or Radarr library must not be inside Downstream's completed folder, and the other way round; the apps warn about it.
- **Finished downloads.** When the app has imported a download and removes it from the client, it disappears from the app's view but stays in Downstream's **History**, where you can still retry or delete it. Downstream never deletes the completed folder of a download for the app; the app moves or deletes it itself.
- Prowlarr only sends NZBs. Lidarr works like Sonarr. Readarr is no longer maintained and is untested.

The details of what Downstream answers are in [specs/sabnzbd.md](specs/sabnzbd.md).
