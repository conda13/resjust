# resjust



## About

resjust is an addon for k8s cluster to export resource usage/limits of pods
for future analysis and recommendations for finely tuning the resource section.

## Run
go mod tidy  
go bulid -o collector  
./collector

## Prerequisits
Have k8s config file with name "config" alongside binary  
Optional: Set $NAMESPACE string variable to select custom namespaces  
Example: export NAMESPACE=ns1,ns2,ns3
