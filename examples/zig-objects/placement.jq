[.[] | select(.command == "build-obj")] as $objects
| ($objects | map(.name) | sort) == ["add", "mul"]
  and all($objects[]; .event == "remote" and .cached == false and (.worker | type == "string" and length > 0))
  and ($objects | map(.worker) | unique | length) == 2
  and any(.[]; .command == "build-exe" and .name == "calc" and .event == "local")
