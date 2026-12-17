# Goal
Fix loans that are still open although they have a return date.

# Steps
1. Run the script with `check <file>`.
2. For each row, ask whether the book was really returned. Ask everything at once.
3. List the ids that will change and wait for confirmation.
4. Run the script with `return <file> <id>...`, only with the confirmed ids.
5. Check again and summarize the result.

# Cautions
- Change the file only through the script.
