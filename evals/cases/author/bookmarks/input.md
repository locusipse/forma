So this is a little bookmark manager for the command line. You add a link with
bookmark add, give it some tags if you want, and it goes into one file in your
home folder. When you add a link it should go and fetch the page's title from
the web so you don't have to type one. Then bookmark find takes a word or a tag
and lists the matches, newest first. Bookmark export writes an HTML file in the
usual bookmarks format so a browser can import it. I want the same link not to
end up in the list twice, but I'm not sure whether that should refuse the second
add or just add the tag to the one that's there. Also no idea yet what happens
if the page can't be reached when you add a link.
