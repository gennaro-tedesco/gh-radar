<h1 align="center">
  <br>
  <img width="150" height="150" src="logo.png">
  <br>
</h1>
<h4 align="center">Your github activity on the radar</h4>
<h3 align="center">
  <a href="#Installation">Installation</a> •
  <a href="#Usage">Usage</a> •
  <a href="#Customisation">Customisation</a> •
  <a href="#Feedback">Feedback</a>
</h3>

Get rid of the GitHub web interface once and for all.

`gh-radar` brings all your pull requests and their activity into one interactive terminal dashboard, across repositories and organisations. No more hopping from one repository to another: keep it all on your radar 󰐷.

## Installation

```
gh extension install gennaro-tedesco/gh-radar
```

## Usage

Get started!

```
gh radar
```

opens a self-explanatory TUI to browse all that is relevant for you and nothing else.

| tab | description |
| :------------ | :----------------------------------------------- |
| my PRs | pull requests you have opened |
| review | pull requests where your review has been requested |
| mentions | pull requests where you have been mentioned, or opened by others on your repositories |

Browse the list to see the repository, branch, PR number and title, approval status, checks and comment counts. Fuzzy search by text or PR number to quickly find what you are after. The preview on the right shows the details of the selected pull request and its activity. Press `enter` to open the PR in your browser.

### Activity

Lists are refreshed automatically: new comments, reviews, changes to checks and PR status are highlighted in the dashboard with different colours, according to the event. PR preview shows the details of what changed since the last view.

### Repositories

Press `z` to open a side panel listing all the repositories you have access to. Fuzzy search with `/` and press `enter` to open the repository in your browser.

## Customisation

Settings `?` can be customised to change refresh rate, UI look and PR groupings. Likewise, learn all the navigation shortcuts!

## Feedback

If you find `gh-radar` useful, consider giving it a ⭐! Suggestions and pull requests are most welcome.

See also the rest of the extension family:

- [gh-s](https://github.com/gennaro-tedesco/gh-s) to search for repositories interactively
- [gh-i](https://github.com/gennaro-tedesco/gh-i) to search for your GitHub issues interactively
- [gh-f](https://github.com/gennaro-tedesco/gh-f) to navigate your git workflow with `fzf`
