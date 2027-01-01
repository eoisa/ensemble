# Try your first mission in Ensemble

You run a sample app called Orbit. People who join by invitation are less likely to open a project than people who sign up directly. Find out what the team can fix and what you would still want to measure.

**This is a supervised local alpha.** Use only the sample data. The demo has selectable identities and a shared conversation. Never enter private details, upload work files, paste credentials or use a real customer account. This exercise cannot charge a model account, open a real pull request or release a change.

## For testers

1. Ask your host to open the guided mission in a new private browser window. Choose **Alex Morgan** at **Northstar Studio**, then **Continue**.
2. Read the goal and the two signup rates. Choose **Start practice run**. The first team follows a script. It runs real checks against the sample product.
3. Open **Suggested questions** beside the lead conversation. Choose **What did you assume and why?** Edit if you like, then **Ask lead**. A question will appear in the shared conversation.
4. Open **Plan and outcome** and **Evidence**. In your own words, what changed for the person signing in? Would you trust the change? What evidence is missing?
5. If available, choose **Try another guided run**, select **On-device team** and choose **Start on-device mission**. This team uses a local model. It can take longer or stop without a fix. If it stops, ask **What do you need from me?** Tell your host where you got stuck.

If a submission is uncertain, use **Retry submission** on that page. It reuses the same request. If you have already left the page, check **Missions** before starting again.

When you finish, tell the host which step felt unclear, what you expected and what actually happened. There is no need to share a screenshot or a log.

![The guided mission shows Orbit's two signup rates, a sample goal and a choice of teams](screenshots/alpha.png)

## For the person running the session

Use a trusted computer and one participant at a time. The launch link works only on the computer running the service. Run it in person or share the app window with a facilitator. **Keep the demo on loopback.** Anyone with access to the demo can choose an administrator identity.

After the [local prerequisites](../README.md#run-locally), use a fresh checkout. The first setup needs a network connection.

```sh
git clone https://github.com/eoisa/isa-harness.git
cd isa-harness
make bootstrap
make alpha
```

* For both teams, use `make alpha-device` in place of `make alpha` on a [supported machine](on-device.md#start). Allow about 3 GB extra for the first download. The launcher checks the local model files before use.
* Open the printed `http://127.0.0.1:…/#alpha` link in a fresh private window. The port varies. If you are already in the local development console, **New here? Try a guided mission** opens the same exercise with your existing history. For a new participant, always use the fresh launcher.
* The practice team uses simulated funds. The dollar amounts in this demo do not represent a real bill. The optional model runs on the host. Each guided mission creates a workspace-readable thread and limits forum inputs to that team's thread.
* Close the window and press **Ctrl+C** in the launcher terminal between testers. Wait for the message confirming removal of the temporary database. The launcher's private configuration also expires. Downloaded files remain in the browser's download directory. An interrupted or crashed host can leave local files or a temporary database behind.
* The launcher uses a new [local database](https://www.postgresql.org/docs/17/app-createdb.html) with a random name. On shutdown it [removes that database](https://www.postgresql.org/docs/17/app-dropdb.html) without forcing other connections closed. It leaves the development cluster and its normal history in place. Use `make stop` when no sessions or other local tools are using that cluster.

### What to observe

Before explaining anything, ask the tester what they think will happen and whether the run can publish or spend money. Record the version, team choice, whether help was needed, where the tester hesitated, whether they found the evidence and what they thought went live. Keep feedback outside the disposable workspace. Record failures and stops alongside successes.

The practice reference moves from 22/28 to 28/28. Six people returning after sign-in should reach the invited workspace. The on-device checker uses a larger set of 84 examples. It withholds a change if even one fails. A passing run demonstrates behavior in these examples. An improvement in customer activation would require [measurements after release](measurements.md).

Use this session to learn whether someone can direct a team and judge the result. A [real customer pilot](first-pilot.md) requires its own access, controls and evidence. See [current limitations](status.md) before considering it.
