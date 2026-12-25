-- Cove.app: runs the cove node in the background while the app is open.
-- Opening it starts Cove, clicking its Dock icon opens the page again, and
-- quitting it stops Cove. The node is a separate file (~/.local/bin/cove), so
-- its self-update can replace it without touching this app.

property nodePID : ""

-- shell lines shared by everything below; the log holds the UI key, so only
-- this user may read it
on sh(command)
	return do shell script "umask 077; BIN=\"$HOME/.local/bin/cove\"; LOG=\"$HOME/Library/Logs/Cove/node.log\"; " & command
end sh

on startNode()
	set nodePID to sh("mkdir -p \"${LOG%/*}\"; nohup \"$BIN\" >\"$LOG\" 2>&1 </dev/null & echo $!")
end startNode

on nodeAlive()
	if nodePID is "" then return false
	return sh("ps -o comm= -p " & nodePID & " | grep -c '/cove$' || true") is not "0"
end nodeAlive

on run
	startNode()
end run

on reopen
	if nodeAlive() then
		sh("URL=$(sed -n 's/.*  open:  *//p' \"$LOG\" | tail -1); [ -z \"$URL\" ] || open \"$URL\"")
	else
		startNode()
	end if
end reopen

on idle
	if nodePID is not "" and not nodeAlive() then
		set nodePID to ""
		set why to sh("grep -v 'key' \"$LOG\" | tail -n 3")
		activate
		display alert "Cove stopped" message why as critical buttons {"OK"}
		quit
	end if
	return 3
end idle

on quit
	if nodeAlive() then sh("kill " & nodePID & "; for i in 1 2 3 4 5 6 7 8 9 10; do kill -0 " & nodePID & " 2>/dev/null || break; sleep 0.3; done")
	set nodePID to ""
	continue quit
end quit
