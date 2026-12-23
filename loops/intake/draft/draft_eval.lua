-- The eval of the draft bundle, on brain dumps written for it: each is a drop in a graph of evals/cases/intake/, and a case
-- holds what `forma intake` gives of it. `contradiction` goes against an accepted decision, and `contradiction-answered` is
-- the same drop with the author's answer. `no-place` is drafted again after `forma propose` refused its first edits.
--
-- The scorers check structure and facts: which systems and lines a draft is about, that a choice is a decision or a question
-- as the drop has it and a rule is neither, that a statement's words are in its lines. None checks wording. The program has the last word on the
-- edits, and evals/test_intake.py puts every recorded reply through it.
--
-- THE RECORDINGS ARE NOT A MODEL'S. testdata/draft_eval/recordings.jsonl was made with `centurion eval --live --update`
-- against the stand-in loops/intake/testdata/claude, which answers from replies written by hand. They show the loop's shape,
-- the repair of a refused reply (the case `two-systems`) included, and nothing about a model's judgment.
--
-- Each recording holds the text of the steer and author skills and of the graph format, so a change to one of them makes
-- it miss. Remake them with `python3 loops/intake/testdata/record.py`.

-- The sandbox has no string patterns, so these compare characters.

-- A text with every run of spaces and line ends as one space.
local function squeezed(text)
  local out, gap = {}, false
  for at = 1, #text do
    local c = string.sub(text, at, at)
    if c == " " or c == "\n" or c == "\t" then
      gap = #out > 0
    else
      out[#out + 1] = (gap and " " or "") .. c
      gap = false
    end
  end
  return table.concat(out)
end

local function holds(text, words)
  for at = 1, #text - #words + 1 do
    if string.sub(text, at, at + #words - 1) == words then
      return true
    end
  end
  return false
end

local function said_in(drop, first, last)
  local lines = {}
  for at = first, last do
    lines[#lines + 1] = drop.lines[at].text
  end
  return squeezed(table.concat(lines, " "))
end

-- The nodes the draft was given and those it adds, by ID or label: their kind and parent.
local function nodes_of(case, output)
  local nodes = {}
  for _, node in ipairs(case.input.nodes) do
    nodes[node.id] = json.decode(node.manifest)
  end
  for _, edit in ipairs(output.edits) do
    if edit.op == "add" then
      nodes[edit.node] = json.decode(edit.manifest)
    end
  end
  return nodes
end

local function overlaps(each, span)
  return each.first <= span[2] and span[1] <= each.last
end

-- Whether a node of this kind that the draft adds is stated in the lines of the span; with a part, in a statement of that part.
local function stated(case, output, kind, span, part)
  local nodes, added = nodes_of(case, output), {}
  for _, edit in ipairs(output.edits) do
    added[edit.node] = edit.op == "add"
  end
  for _, each in ipairs(output.statements) do
    if added[each.node] and nodes[each.node].kind == kind and (part == nil or each.part == part) and overlaps(each, span) then
      return true
    end
  end
  return false
end

local function used_lines(output)
  local used = {}
  for _, each in ipairs(output.statements) do
    for at = each.first, each.last do
      used[at] = true
    end
  end
  return used
end

-- Whether a decision settles a question that was open or replaces a decision. A rule that does neither belongs on a node.
local function settles(case, decision)
  local cited = {}
  for _, cite in ipairs(decision.cites or {}) do
    cited[cite.ref] = true
  end
  for _, node in ipairs(case.input.nodes) do
    local kind = json.decode(node.manifest).kind
    if kind == "question" and node.status == "open" and cited[node.id]
      or kind == "decision" and node.status == "accepted" and decision.supersedes == node.id then
      return true
    end
  end
  return false
end

return {
  grants = {
    {
      capability = "turn.call",
      limits = {
        vendors = { "claude" },
        models = { claude = { "sonnet" } },
        efforts = { claude = { "medium" } },
        max_budget_usd = 2,
        max_deadline_ms = 600000,
      },
    },
    -- The checkout this file is in, from testdata/draft_eval/, so the eval reads the plugin's own skills.
    { capability = "workspace.read", limits = { repository = "../../../../.." } },
  },
  cases_from = {
    "cases/two-systems.json",
    "cases/new-system.json",
    "cases/open-choice.json",
    "cases/contradiction.json",
    "cases/contradiction-answered.json",
    "cases/no-place.json",
  },
  scorers = {
    -- A drop that goes against the graph is asked about before anything is drafted, and no other is.
    asks_or_edits = function(case, output)
      local must = case.expect.asks
      if must == nil then
        return #output.asks == 0 and #output.edits > 0, #output.asks .. " questions and " .. #output.edits .. " edits"
      end
      for _, ask in ipairs(output.asks) do
        if ask.id == must.id and overlaps(ask, must.lines) then
          return #output.edits == 0 and #output.statements == 0, "it asks, and has " .. #output.edits .. " edits"
        end
      end
      return false, "it does not ask about " .. must.id
    end,
    words = function(case, output)
      for _, each in ipairs(output.statements) do
        local words = squeezed(each.words)
        if words == "" or not holds(said_in(case.input.drop, each.first, each.last), words) then
          return false, each.node .. " " .. each.part .. " is stated in words its lines do not have"
        end
      end
      return true
    end,
    lines = function(case, output)
      local used = used_lines(output)
      for _, at in ipairs(case.expect.placed or {}) do
        if not used[at] then
          return false, "line " .. at .. " is not used"
        end
      end
      for _, at in ipairs(case.expect.unplaced or {}) do
        if used[at] then
          return false, "line " .. at .. " is for nobody and is used"
        end
      end
      return true
    end,
    systems = function(case, output)
      local nodes, touched = nodes_of(case, output), {}
      for _, edit in ipairs(output.edits) do
        local id = edit.node
        while nodes[id] ~= nil and nodes[id].kind ~= "system" and nodes[id].parent ~= nil do
          id = nodes[id].parent
        end
        touched[id] = true
      end
      for _, id in ipairs(case.expect.systems or {}) do
        if not touched[id] then
          return false, "nothing is for the system " .. id
        end
      end
      return true
    end,
    kinds = function(case, output)
      local nodes, count, removed = nodes_of(case, output), {}, {}
      for _, edit in ipairs(output.edits) do
        if edit.op == "add" then
          local kind = nodes[edit.node].kind
          count[kind] = (count[kind] or 0) + 1
        elseif edit.op == "remove" then
          removed[edit.node] = true
        end
      end
      for kind, least in pairs(case.expect.adds or {}) do
        if (count[kind] or 0) < least then
          return false, "it adds " .. (count[kind] or 0) .. " of kind " .. kind
        end
      end
      for _, id in ipairs(case.expect.removes or {}) do
        if not removed[id] then
          return false, id .. " is not removed"
        end
        removed[id] = nil
      end
      return next(removed) == nil, "removes no other"
    end,
    choices = function(case, output)
      for _, edit in ipairs(output.edits) do
        local added = edit.op == "add" and json.decode(edit.manifest) or {}
        if added.kind == "decision" and not settles(case, added) then
          return false, edit.node .. " is a decision that settles no open question and replaces no decision"
        end
      end
      for _, span in ipairs(case.expect.decided or {}) do
        if not stated(case, output, "decision", span, "node") then
          return false, "no decision comes from line " .. span[1]
        end
      end
      for _, span in ipairs(case.expect.left_open or {}) do
        if stated(case, output, "decision", span) or not stated(case, output, "question", span) then
          return false, "line " .. span[1] .. " leaves a choice open, and no question or a decision comes from it"
        end
      end
      return true
    end,
    skills_named = function(_, output)
      return #output.skill_sha256 == 3 and #output.skill_sha256[1] == 64
    end,
  },
}
