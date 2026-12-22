<p align="center">
  <img src="assets/logo.svg" width="300" alt="Ready, Go!">
</p>

<p align="center">
  A real-time multiplayer quiz game written in Go.
</p>

<p align="center">
  <a href="https://github.com/Esat-cpu/ready-go/releases/latest"><img src="https://img.shields.io/github/v/release/Esat-cpu/ready-go" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/Esat-cpu/ready-go" alt="License"></a>
</p>

<p align="center">
  <img src="assets/screenshots/admin-lobby.png" width="720" alt="Administrator lobby with the player list, lobby chat and join QR code">
</p>

## Overview

Ready, Go! is a browser-based multiplayer quiz game designed
to run on a local network without requiring internet access.

The project explores Go's suitability for concurrent network
applications, with an emphasis on resource efficiency,
connection management, simplicity and ease of deployment.

## Features

- Real-time communication over WebSockets
- Multiplayer lobby and session management
- Local network IP detection and offline QR code join
- Lobby chat with join and leave notifications
- Custom quizzes, created in the browser or loaded from
  JSON files
- Timed questions and speed-based scoring
- Jokers that eliminate wrong options, with the number
  per player set by the administrator
- Personalised answer feedback and answer distribution
- Live leaderboards and a final podium
- Automatic reconnection and game state recovery,
  including after a browser restart during a game
- Background music on the administrator screen that
  follows the game
- Player presence tracking
- Administrator-controlled game progression, with the
  option to end the game early
- Responsive interface with light and dark themes

## Screenshots

| Joining | Lobby chat | Question | Joker used | Final results |
|:---:|:---:|:---:|:---:|:---:|
| <img src="assets/screenshots/player-join.png" width="135" alt="Join screen"> | <img src="assets/screenshots/player-lobby-chat.png" width="135" alt="Lobby chat"> | <img src="assets/screenshots/player-question.png" width="135" alt="Question with the joker button"> | <img src="assets/screenshots/player-joker.png" width="135" alt="Question with a wrong option eliminated by a joker"> | <img src="assets/screenshots/player-final-dark.png" width="135" alt="Final results in the dark theme"> |

The administrator runs the game on a projector and can create
quizzes in the browser:

| Answer distribution | Final podium | Quiz editor |
|:---:|:---:|:---:|
| <img src="assets/screenshots/admin-result.png" width="242" alt="Answer distribution after a question"> | <img src="assets/screenshots/admin-final.png" width="242" alt="Final podium and rankings"> | <img src="assets/screenshots/admin-quiz-editor.png" width="242" alt="Quiz editor with a question and its options"> |

## How It Works

- Each connection has a reader, a writer and a heartbeat
  goroutine. Only the writer writes to the WebSocket.
- Game messages and chat messages use separate send queues.
  The writer always empties the game queue first, so chat
  traffic cannot delay questions or results.
- If a player's game queue fills up, the connection is closed
  and the player reconnects to the current game state.
  If the chat queue fills up, chat messages are dropped
  instead, so heavy chat never disconnects a player.
- Lobby player list updates are throttled, so many players
  joining at once produce a few updates instead of one per
  player.
- Lobby chat history is limited to the last 50 messages.

## Technologies

- Go
- WebSockets (coder/websocket)
- QR code generation (skip2/go-qrcode)
- HTML, CSS and vanilla JavaScript

## Getting Started

### Prerequisites

- A modern web browser
- Go 1.27.4 or later (only to run from source)

### Download

Ready-to-run programs for Windows, macOS and Linux are available
on the [latest release](https://github.com/Esat-cpu/ready-go/releases/latest)
page. Go does not need to be installed to run them.

| System | File |
|---|---|
| Windows | `ready-go_<version>_windows_amd64.exe` |
| macOS (Apple Silicon) | `ready-go_<version>_darwin_arm64.tar.gz` |
| macOS (Intel) | `ready-go_<version>_darwin_amd64.tar.gz` |
| Linux | `ready-go_<version>_linux_amd64.tar.gz` |
| Linux (ARM, e.g. Raspberry Pi) | `ready-go_<version>_linux_arm64.tar.gz` |

On Windows, run the downloaded `.exe`. On macOS and Linux,
extract the archive and run:

```sh
./ready-go
```

The program accepts the same `-ip`, `-addr` and `-quiz` flags
described under [Running the Server](#running-the-server) and
[Adding Quizzes](#adding-quizzes).

**Windows:** When the firewall asks, allow access; otherwise
players' devices cannot connect. Windows often treats newly
joined networks (such as school or dormitory Wi-Fi) as public,
and allowing only private networks is then not enough. Either
set the network to private in the Wi-Fi settings, or also allow
public networks. If SmartScreen appears, choose "More info" and
then "Run anyway".

**macOS:** The program is not signed, so macOS may block it
on first run. Run the following in the extracted folder:

```sh
xattr -d com.apple.quarantine ready-go
```

Alternatively, after macOS blocks the program, open System
Settings > Privacy & Security and choose "Open Anyway".

### Running the Server

From the project directory, run:

```sh
go run .
```

The player join URL (using the detected local IPv4 address)
and the administrator access code are printed to the terminal
when the server starts. To override the detected IP address,
pass the `-ip` flag (for example, `go run . -ip 192.168.1.10`)
or set the `QUIZ_IP` environment variable.

The server listens on port 8080 by default. To use another port,
pass the `-addr` flag (for example, `go run . -addr :9090`) or set
the `PORT` environment variable.

### Adding Quizzes

To create a quiz in the browser, choose "+ Yeni yarışma" in the
administrator lobby. The quiz editor opens in a new tab, and the
finished quiz appears in the lobby without a restart. Quizzes
added this way are lost when the server stops, so the editor
offers to save them as a JSON file. A saved file can be opened
in the editor again.

To load quiz files at startup, pass them with the `-quiz` flag.
The flag can be repeated to add several quizzes:

```sh
go run . -quiz history.json -quiz science.json
```

A quiz file looks like this:

```json
{
  "title": "History",
  "questions": [
    {
      "text": "In which year did the Ottoman Empire conquer Istanbul?",
      "options": ["1071", "1299", "1453", "1923"],
      "correct_option": 2,
      "duration_seconds": 15
    }
  ]
}
```

Each question needs at least two options. `correct_option` is
the index of the correct option, starting from 0, and
`duration_seconds` can be at most 600. The server checks every
file at startup and does not start if a file is invalid,
printing the file name and the reason.

### Building a Binary

```sh
go build
```

The frontend files are embedded into the binary, so the resulting
executable runs on its own without the `web` directory. Changes to
files under `web` take effect only after rebuilding (`go run .`
rebuilds on every start).

### Accessing the Game

- Player: `http://<local-ip>:8080` (or scan the QR code on the admin screen)
- Administrator: `http://<local-ip>:8080/admin` (or `http://localhost:8080/admin` on the host machine)

Use the administrator access code to log in to the
administration interface.

Once logged in, the administrator lobby displays a QR code
and the local network join URL. Players on the same local
network can join immediately by scanning the QR code with
their device or opening the join URL in a browser.

Music plays on the administrator screen during a game. It is
muffled between questions and becomes clear when a question
starts. To turn it off or on, use the speaker button in the
header or press M.

Closing and reopening the browser during a game returns to the
current game. In the lobby, a player who leaves needs to join
again.

An internet connection is not required once the
dependencies have been downloaded.

## Running Tests

From the project directory, run:

```sh
go test ./...
```

## License

This project is licensed under the MIT License. See the
[LICENSE](LICENSE) file for details.
