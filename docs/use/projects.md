# Projects

A project is a workspace for runs: a name, at most one GitHub repository, defaults for new runs, instructions every run gets, and the people who work in it. It needs only a name; the repository can be connected, changed or removed later.

## The sidebar

The sidebar lists what needs you, then your projects, each with its runs: what waits for you and what works first, then the newest few. **All n** opens the project with the rest. A chevron folds a project away. **No project** holds runs started without one, and runs of projects you are not in.

On a phone, tabs at the bottom take the sidebar's place: **Needs you** (every run that waits for an answer, with a dot while there is one), **Projects**, **New** (Home, to start a run) and **More** (Settings). A tab returns to the page last open in it.

Admins choose **All runs** in the sidebar's menu to see every run and project on the server, private ones included. **Every run in a table** in the same menu lists runs with filters and actions for several at once.

## A project's page

Beside the name, the repository: **No repository · Connect** until there is one; the owner changes it there. Below it, the composer starts a run in the project: it works in the project's repository and starts from its profile and machine. The tabs show its **Runs**, the **Pull requests** its runs opened, and its **Settings**:

- **Name**, **Repository** with the branch new runs start from, and **Instructions**: every run of the project gets them, after its profile's instructions.
- **New runs**: the profile and machine they start from, and who sees them. A profile or machine removed since gives way to the server's default.
- **People**: the owner and the people added. They start runs in the project and see what is shared with it.

Only the project's owner and admins change or delete it. Deleting a project keeps its runs, without a project and private, and removes its folders.

## The project's folder

The runs of a project share a folder, `/project` in their sandboxes, that outlives every run: for notes, test data, downloads, anything later runs should find. Every run of the project uses it, private ones too, and its agent is told about it; the code itself belongs in the repository, in `/work`. Each machine has its own folder for the project, so runs on different machines do not see each other's. A run moved to another project gets that project's folder with its next sandbox.

## Who sees a run

A run is private to the person who started it, unless it is shared with its project; the project's settings decide what new runs are. In a run's menu (**⋯**), its owner or an admin moves it to another project under **Project** and shares it with **Shared with the project**.

Who sees a shared run may read it, send it messages and answer its requests. Only its owner and admins delete it, move it, share it and decide what it may reach. See [Sign-in and access](../operate/access.md).

Through the API and MCP, runs start in a project with `project`; see [Starting a run](../reference/api.md#starting-a-run) and [Integrations](./integrations.md).
