-- Groups the records that one principle answers, by driving the plugin's queue skill for one model turn, and then places
-- the records left alone in a second.
-- Input: {"records": [...]}, rows of `forma query record`, oldest first, each with its "brief", its "choice" and,
-- if it follows any, the names of the decisions in "follows", which count only for the length of the gate's text.
-- Result: {"groups": [{"title", "recommendation", "undo", "records": [{"id", "choice"}]}], "skill_sha256", "cost_usd"}.
-- The choices are the ones given: grouping changes none. The groups are in the order of their oldest records, and so are the records in each.

local wf = require("centurion.workflow")

local SKILL = "plugins/forma/skills/queue/SKILL.md"
local MAX_GROUP_RECORDS = 12
-- A group is shown to a person at one gate, whose text Centurion holds to 16 KiB. What the loop adds around a record's
-- name, brief, choice and own recommendation is under 100 bytes, and so is what it adds around a decision's name.
local MAX_GROUP_BYTES = 15000
local RECORD_MARGIN = 100

local records = json.decode(workflow.input()).records
if #records < 1 then
  return wf.fail("invalid_input", "there are no records to group")
end

local skill = json.decode(workflow.activity("skill", "centurion.read_file@1", json.encode({ path = SKILL })))
if skill.outcome ~= "read" or skill.truncated or skill.encoding ~= "utf8" then
  return wf.fail("skill_unreadable", SKILL .. " could not be read whole: " .. skill.outcome)
end

local asked, place = {}, {}
for index, record in ipairs(records) do
  place[record.id] = index
  local about = {}
  for at, node in ipairs(record.about) do
    about[at] = { name = node.name, kind = node.kind, intent = node.intent }
  end
  asked[index] = {
    id = record.id,
    kind = record.kind,
    name = record.name,
    text = record.text,
    options = json.array(record.options),
    recommend = record.recommend,
    undo = record.undo,
    about = json.array(about),
    brief = record.brief,
    choice = record.choice,
  }
end
local group_schema = {
  type = "object",
  required = json.array({ "groups" }),
  additionalProperties = false,
  properties = {
    groups = {
      type = "array",
      items = {
        type = "object",
        required = json.array({ "title", "recommendation", "records" }),
        additionalProperties = false,
        properties = {
          title = { type = "string" },
          recommendation = { type = "string" },
          records = { type = "array", items = { type = "string" } },
        },
      },
    },
  },
}

-- What a group costs to undo is worked out here and not asked of the model: it is that of its most expensive record.
local RANK = { cheap = 1, costly = 2, ["one-way"] = 3 }
local function undo_of(members)
  local undo = "unstated"
  for _, member in ipairs(members) do
    local each = records[place[member.id]].undo
    if each ~= nil and (undo == "unstated" or RANK[each] > RANK[undo]) then
      undo = each
    end
  end
  return undo
end

local function by_place(a, b)
  return place[a.id] < place[b.id]
end

local function by_oldest(a, b)
  return by_place(a.records[1], b.records[1])
end

local function too_long(group)
  local bytes = #group.title + #group.recommendation
  for _, member in ipairs(group.records) do
    local record = records[place[member.id]]
    bytes = bytes + #record.name + #record.brief + #record.choice + #(record.recommend or "") + RECORD_MARGIN
    for _, name in ipairs(record.follows or {}) do
      bytes = bytes + #name + RECORD_MARGIN
    end
  end
  return bytes > MAX_GROUP_BYTES
end

local function finish(group)
  table.sort(group.records, by_place)
  group.undo = undo_of(group.records)
  group.records = json.array(group.records)
end

-- The groups as the result holds them, or nil and what is wrong with the reply.
local function read_groups(reply)
  local seen, groups = {}, {}
  for at, group in ipairs(reply.groups) do
    if group.title == "" or group.recommendation == "" then
      return nil, "group " .. at .. " has no title or no recommendation"
    elseif #group.records < 1 or #group.records > MAX_GROUP_RECORDS then
      return nil, "the group \"" .. group.title .. "\" has " .. #group.records .. " records, not 1 to " .. MAX_GROUP_RECORDS
    end
    local members = {}
    for index, id in ipairs(group.records) do
      if place[id] == nil then
        return nil, "it groups " .. id .. ", which is not one of the records"
      elseif seen[id] then
        return nil, id .. " is in more than one place"
      end
      seen[id] = true
      members[index] = { id = id, choice = records[place[id]].choice }
    end
    groups[at] = { title = group.title, recommendation = group.recommendation, records = members }
    if too_long(groups[at]) then
      return nil, "the group \"" .. group.title .. "\" is too long to show at one gate: split it or shorten its text"
    end
    finish(groups[at])
  end
  for _, record in ipairs(records) do
    if not seen[record.id] then
      return nil, "it leaves out " .. record.id
    end
  end
  table.sort(groups, by_oldest)
  return groups
end

-- One turn's answer as `read` gives it. A reply that cannot be used gets one more turn, told what was wrong; a second one
-- ends the run with `code`.
local cost = 0
local function ask(task, schema, read, code)
  local problem = nil
  for _ = 1, 2 do
    local content = { { type = "text", text = "Do the task below." }, { type = "text", text = json.encode(task) } }
    if problem ~= nil then
      content[1].text = "Do the task below. An earlier reply could not be used: " .. problem .. "."
    end
    local reply = wf.model({
      vendor = "claude",
      model = "sonnet",
      effort = "medium",
      system = skill.content,
      messages = { { role = "user", content = content } },
      response_schema = schema,
      max_budget_usd = 2,
      deadline_ms = 600000,
    })
    for _, call in ipairs(reply.model_calls or {}) do
      cost = cost + (type(call.cost_usd) == "number" and call.cost_usd or 0)
    end
    if reply.outcome == "completed" then
      local answer
      answer, problem = read(reply.structured)
      if answer ~= nil then
        return answer
      end
    elseif reply.outcome == "invalid_output" then
      problem = "it was not the JSON object the task asks for"
    else
      return wf.fail("turn_" .. reply.outcome, "the model turn did not complete: " .. reply.outcome)
    end
  end
  return wf.fail(code, "two replies could not be used; the last: " .. problem)
end

local groups = ask({ task = "group", records = json.array(asked) }, group_schema, read_groups, "invalid_groups")

-- The first turn holds the whole queue and leaves alone records that a group's sentence answers. The second turn sees
-- only those records and the sentences.
local shared, alone, shown, left = {}, {}, {}, {}
for _, group in ipairs(groups) do
  if #group.records == 1 then
    local id = group.records[1].id
    alone[id] = group
    left[#left + 1] = asked[place[id]]
  else
    local members = {}
    for at, member in ipairs(group.records) do
      members[at] = { id = member.id, name = records[place[member.id]].name, choice = member.choice }
    end
    shared[#shared + 1] = group
    shown[#shown + 1] = {
      group = #shared,
      title = group.title,
      recommendation = group.recommendation,
      records = json.array(members),
    }
  end
end

local place_schema = {
  type = "object",
  required = json.array({ "joins", "groups" }),
  additionalProperties = false,
  properties = {
    joins = {
      type = "array",
      items = {
        type = "object",
        required = json.array({ "record", "group" }),
        additionalProperties = false,
        properties = { record = { type = "string" }, group = { type = "integer" } },
      },
    },
    groups = group_schema.properties.groups,
  },
}

-- All groups after the records left alone are placed, or nil and what is wrong with the reply. It builds new groups and
-- leaves the first turn's as they are, because a refused reply gets another try.
local function read_places(reply)
  local placed, out = {}, {}
  for at, group in ipairs(shared) do
    local members = {}
    for index, member in ipairs(group.records) do
      members[index] = member
    end
    out[at] = { title = group.title, recommendation = group.recommendation, records = members }
  end
  local function take(id, group)
    if alone[id] == nil then
      return id .. " is not one of the records left alone"
    elseif placed[id] then
      return id .. " is in more than one place"
    end
    placed[id] = true
    group.records[#group.records + 1] = { id = id, choice = records[place[id]].choice }
  end
  for _, join in ipairs(reply.joins) do
    local group = join.group >= 1 and join.group <= #shared and out[join.group] or nil
    if group == nil then
      return nil, "there is no group " .. tostring(join.group) .. " for " .. join.record .. " to join"
    end
    local wrong = take(join.record, group)
    if wrong ~= nil then
      return nil, wrong
    end
  end
  for at, new in ipairs(reply.groups) do
    if new.title == "" or new.recommendation == "" then
      return nil, "new group " .. at .. " has no title or no recommendation"
    elseif #new.records < 2 then
      return nil, "the new group \"" .. new.title .. "\" has fewer than 2 records: leave a record that stays alone out of the reply"
    end
    local group = { title = new.title, recommendation = new.recommendation, records = {} }
    for _, id in ipairs(new.records) do
      local wrong = take(id, group)
      if wrong ~= nil then
        return nil, wrong
      end
    end
    out[#out + 1] = group
  end
  for _, group in ipairs(out) do
    if #group.records > MAX_GROUP_RECORDS then
      return nil, "the group \"" .. group.title .. "\" would have " .. #group.records .. " records, more than " .. MAX_GROUP_RECORDS
    elseif too_long(group) then
      return nil, "the group \"" .. group.title .. "\" would be too long to show at one gate"
    end
    finish(group)
  end
  for id, group in pairs(alone) do
    if not placed[id] then
      out[#out + 1] = group
    end
  end
  table.sort(out, by_oldest)
  return out
end

if #left > 0 and #groups > 1 then
  groups = ask({ task = "place", groups = json.array(shown), records = json.array(left) }, place_schema, read_places,
    "invalid_places")
end

return workflow.complete(json.encode({ groups = json.array(groups), skill_sha256 = skill.sha256, cost_usd = cost }))
