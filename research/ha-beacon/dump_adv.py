import sys,json; sys.path.insert(0,sys.argv[1]+'/telink/tests')
import test_beacon as t
p=t.Beacon(); out=[]; clock=0
def go(ms,home=False):
    global clock
    for _ in range(ms//10):
        n=len(p.sent); p.run(10,home=home); clock+=10
        for io,pdu in p.sent[n::3]: out.append((clock/1000,pdu.hex()))
go(150,True); go(6000); go(100,True); go(6000)
json.dump(out,open(sys.argv[2],'w')); print(len(out),'advertising events, last at',out[-1][0],'s'); print(out[0][1])
